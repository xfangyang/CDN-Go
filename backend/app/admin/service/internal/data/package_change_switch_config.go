package data

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/configstate"
	"cdn-go/app/admin/service/internal/data/ent/linemember"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/nodeconfigversion"
	"cdn-go/app/admin/service/internal/data/ent/nodelifecycleoperation"
	"cdn-go/app/admin/service/internal/data/ent/packagechange"
)

func packageConfigLineIDs(primary uint64, backup *uint64) []uint64 {
	ids := []uint64{primary}
	if backup != nil && *backup != primary {
		ids = append(ids, *backup)
	}
	return ids
}

func packageConfigLineNodes(ctx context.Context, c *ent.Client, groups []uint64) ([]uint64, error) {
	if len(groups) == 0 {
		return nil, nil
	}
	var ids []uint64
	err := c.LineMember.Query().Where(linemember.LineGroupIDIn(groups...)).Select(linemember.FieldNodeID).Scan(ctx, &ids)
	return unionDNSIDs(nil, ids), err
}

func packageConfigBuildableNodes(ctx context.Context, c *ent.Client, ids []uint64) ([]uint64, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return c.Node.Query().Where(node.IDIn(ids...), node.DeletedAtIsNil(), node.StatusEQ(node.StatusENABLED), node.TypeNotNil()).
		Order(node.ByID()).IDs(ctx)
}

// Retain authoritative recipients in the membership transaction. A node can
// join and leave a line between worker polls, including during DNS drain.
func (r *LineGroupRepo) rememberPackageSwitchMembers(ctx context.Context, c *ent.Client, groups, ids []uint64, now time.Time) error {
	if r.DNS.PackageDNS == nil || len(groups) == 0 || len(ids) == 0 {
		return nil
	}
	changes, err := packageConfigSwitches(c).Where(packagechange.Or(
		packagechange.OldLineGroupIDIn(groups...), packagechange.OldBackupLineGroupIDIn(groups...),
		packagechange.NewLineGroupIDIn(groups...), packagechange.NewBackupLineGroupIDIn(groups...),
	)).All(ctx)
	if err != nil {
		return err
	}
	for _, change := range changes {
		state, err := readPackageSwitchState(change)
		if err != nil {
			return err
		}
		oldSide := slices.ContainsFunc(packageConfigLineIDs(change.OldLineGroupID, change.OldBackupLineGroupID),
			func(id uint64) bool { return slices.Contains(groups, id) })
		newSide := slices.ContainsFunc(packageConfigLineIDs(change.NewLineGroupID, change.NewBackupLineGroupID),
			func(id uint64) bool { return slices.Contains(groups, id) })
		switch state.Phase {
		case packageSwitchPublishing, packageSwitchDNS, packageSwitchDraining:
		case packageSwitchWithdrawing:
			if oldSide && change.Status != packagechange.StatusFAILED {
				pkg, err := readUserPackage(ctx, c, change.UserPackageID, 0)
				if err != nil {
					return err
				}
				oldSide = !now.Before(pkg.ExpiresAt)
			} else {
				oldSide = false
			}
		default:
			continue
		}
		if !oldSide && !newSide {
			continue
		}
		oldNodes := state.Config.OldNodes
		if oldSide {
			oldNodes = unionDNSIDs(oldNodes, ids)
		}
		allNodes := unionDNSIDs(state.Config.AllNodes, ids)
		if slices.Equal(state.Config.OldNodes, oldNodes) && slices.Equal(state.Config.AllNodes, allNodes) {
			continue
		}
		state.Config.OldNodes, state.Config.AllNodes = oldNodes, allNodes
		raw, err := json.Marshal(state)
		if err != nil {
			return err
		}
		if err = c.PackageChange.UpdateOne(change).SetSwitchStateJSON(raw).Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

// R-PKG-20 / U-087: retain old recipients and persist a fresh generation for
// newly eligible targets. A nil Required map starts a full publication round.
// The caller saves the state in this inventory-fenced transaction.
func refreshPackageSwitchConfigTx(ctx context.Context, tx *ent.Tx, change *ent.PackageChange, state *packageSwitchState, now time.Time) error {
	c := tx.Client()
	oldNodes, err := packageDeliveryLineNodes(ctx, c, packageConfigLineIDs(change.OldLineGroupID, change.OldBackupLineGroupID))
	if err != nil {
		return err
	}
	newNodes, err := packageDeliveryLineNodes(ctx, c, packageConfigLineIDs(change.NewLineGroupID, change.NewBackupLineGroupID))
	if err != nil {
		return err
	}
	waitNodes := newNodes
	if change.Mode == packagechange.ModeBACKUP && !state.RestoreCNAME {
		waitNodes, err = packageDeliveryLineNodes(ctx, c, []uint64{backupLineValue(change.NewBackupLineGroupID)})
		if err != nil {
			return err
		}
	}
	waitNodes, err = packageConfigBuildableNodes(ctx, c, waitNodes)
	if err != nil {
		return err
	}
	retainedOld := unionDNSIDs(state.Config.OldNodes, oldNodes)
	config := packageSwitchConfig{
		OldNodes: retainedOld,
		AllNodes: unionDNSIDs(state.Config.AllNodes, unionDNSIDs(retainedOld, newNodes)),
		Required: make(map[uint64]uint64, len(waitNodes)),
	}
	var publish []uint64
	for _, id := range waitNodes {
		config.Required[id] = state.Config.Required[id]
		if config.Required[id] == 0 {
			publish = append(publish, id)
		}
	}
	if state.Config.Required == nil {
		publish = config.AllNodes
	} else {
		// A new old-side member needs the retained package. A removed target
		// needs a fresh snapshot so it cannot retain a stale new-side package.
		for _, id := range oldNodes {
			if _, alreadyOld := slices.BinarySearch(state.Config.OldNodes, id); !alreadyOld {
				publish = append(publish, id)
			}
		}
		for id := range state.Config.Required {
			if _, stillRequired := config.Required[id]; !stillRequired {
				publish = append(publish, id)
			}
		}
	}
	publish, err = packageConfigBuildableNodes(ctx, c, publish)
	if err != nil {
		return err
	}
	generation, err := recordConfigChangeGenerationTx(ctx, tx, "user_package", change.UserPackageID, "PACKAGE_SWITCH_PUBLISH", publish, now)
	if err != nil {
		return err
	}
	for id, floor := range config.Required {
		if floor == 0 {
			config.Required[id] = generation
		}
	}
	state.Config = config
	return nil
}

// U-088: cancellation withdraws every affected placement. Successful cutover
// withdraws only nodes outside the current new side. Each eligible recipient
// keeps its original withdrawal floor until it applies a current snapshot.
func withdrawPackageSwitchConfigTx(ctx context.Context, tx *ent.Tx, change *ent.PackageChange, state *packageSwitchState, cancelled bool, now time.Time) error {
	c := tx.Client()
	oldNodes, err := packageDeliveryLineNodes(ctx, c, packageConfigLineIDs(change.OldLineGroupID, change.OldBackupLineGroupID))
	if err != nil {
		return err
	}
	newNodes, err := packageDeliveryLineNodes(ctx, c, packageConfigLineIDs(change.NewLineGroupID, change.NewBackupLineGroupID))
	if err != nil {
		return err
	}
	state.Config.OldNodes = unionDNSIDs(state.Config.OldNodes, oldNodes)
	state.Config.AllNodes = unionDNSIDs(state.Config.AllNodes, unionDNSIDs(state.Config.OldNodes, newNodes))
	candidates := slices.Clone(state.Config.AllNodes)
	if !cancelled {
		candidates = slices.DeleteFunc(candidates, func(id uint64) bool {
			_, retained := slices.BinarySearch(newNodes, id)
			return retained
		})
	}
	targets, err := packageSwitchWithdrawalTargets(ctx, c, candidates)
	if err != nil {
		return err
	}
	required := make(map[uint64]uint64, len(targets))
	var publish []uint64
	for _, id := range targets {
		required[id] = state.Withdrawal[id]
		if required[id] == 0 {
			publish = append(publish, id)
		}
	}
	generation, err := recordConfigChangeGenerationTx(ctx, tx, "user_package", change.UserPackageID, "PACKAGE_SWITCH_WITHDRAW", publish, now)
	if err != nil {
		return err
	}
	for id, floor := range required {
		if floor == 0 {
			required[id] = generation
		}
	}
	state.Withdrawal = required
	return nil
}

// An offline enabled node still needs to apply the withdrawal. Inventory
// disable/delete also keeps the dependency while its DNS removal is in flight.
func packageSwitchWithdrawalTargets(ctx context.Context, c *ent.Client, ids []uint64) ([]uint64, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	nodes, err := c.Node.Query().Where(node.IDIn(ids...), node.DeletedAtIsNil(), node.TypeNotNil()).
		Select(node.FieldID, node.FieldStatus, node.FieldLifecycleOperationID).All(ctx)
	if err != nil {
		return nil, err
	}
	var targets, operations []uint64
	retiring := make(map[uint64]uint64)
	for _, n := range nodes {
		switch n.Status {
		case node.StatusENABLED:
			targets = append(targets, n.ID)
		case node.StatusDISABLED, node.StatusDELETING:
			if n.LifecycleOperationID != 0 {
				operations = append(operations, n.LifecycleOperationID)
				retiring[n.LifecycleOperationID] = n.ID
			}
		}
	}
	if len(operations) > 0 {
		pending, err := c.NodeLifecycleOperation.Query().Where(nodelifecycleoperation.IDIn(operations...),
			nodelifecycleoperation.StatusNEQ(nodelifecycleoperation.StatusDONE)).IDs(ctx)
		if err != nil {
			return nil, err
		}
		for _, id := range pending {
			targets = append(targets, retiring[id])
		}
	}
	return targets, nil
}

// Use the current configuration projection and its authenticated APPLIED
// receipt. Heartbeat liveness is independent of successful application.
func packageSwitchResults(ctx context.Context, c *ent.Client, required map[uint64]uint64, now time.Time) (map[uint64]packageSwitchNodeEvidence, error) {
	results := make(map[uint64]packageSwitchNodeEvidence, len(required))
	for id := range required {
		results[id] = packageSwitchNodeEvidence{}
	}
	ids, err := packageConfigBuildableNodes(ctx, c, slices.Sorted(maps.Keys(required)))
	if err != nil || len(ids) == 0 {
		return results, err
	}
	agents, err := c.NodeAgent.Query().Where(nodeagent.NodeIDIn(ids...), nodeagent.CredentialRevokedAtIsNil()).
		Select(nodeagent.FieldNodeID, nodeagent.FieldOnline, nodeagent.FieldLastHeartbeatAt).All(ctx)
	if err != nil {
		return nil, err
	}
	active := make([]uint64, 0, len(agents))
	for _, agent := range agents {
		active = append(active, agent.NodeID)
		results[agent.NodeID] = packageSwitchNodeEvidence{Online: agent.Online && biz.UpgradeOnline(agent.LastHeartbeatAt, now)}
	}
	if len(active) == 0 {
		return results, nil
	}
	states, err := c.ConfigState.Query().Where(configstate.NodeIDIn(active...),
		configstate.StatusIn(configstate.StatusSYNCED, configstate.StatusFAILED)).All(ctx)
	if err != nil {
		return nil, err
	}
	current := make(map[uint64]*ent.ConfigState)
	for _, s := range states {
		if required[s.NodeID] > 0 && s.BuiltGeneration >= required[s.NodeID] && s.BuiltGeneration >= s.RequestedGeneration &&
			s.DesiredVersion > 0 {
			current[s.NodeID] = s
		}
	}
	if len(current) == 0 {
		return results, nil
	}
	versions, err := c.NodeConfigVersion.Query().Where(nodeconfigversion.NodeIDIn(slices.Sorted(maps.Keys(current))...),
		nodeconfigversion.StatusIn(nodeconfigversion.StatusSYNCED, nodeconfigversion.StatusFAILED),
		nodeconfigversion.ResultHashNEQ(""), nodeconfigversion.ResultCiphertextNEQ("")).
		Select(nodeconfigversion.FieldNodeID, nodeconfigversion.FieldVersion, nodeconfigversion.FieldGeneration, nodeconfigversion.FieldStatus).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, version := range versions {
		s := current[version.NodeID]
		if version.Version != s.DesiredVersion || version.Generation != s.BuiltGeneration {
			continue
		}
		evidence := results[version.NodeID]
		evidence.Applied = s.Status == configstate.StatusSYNCED && version.Status == nodeconfigversion.StatusSYNCED && s.AppliedVersion == version.Version
		evidence.Failed = s.Status == configstate.StatusFAILED && version.Status == nodeconfigversion.StatusFAILED
		results[version.NodeID] = evidence
	}
	return results, nil
}
