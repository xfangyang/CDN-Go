package agentupgrade

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"time"

	"cdn-go/pkg/licenseproto"
)

const HealthTimeout = 5 * time.Minute
const Observation = 5 * time.Minute
const OfflineAfter = 60 * time.Second

var ErrPayload = errors.New("AGENT_UPGRADE_PAYLOAD_INVALID")

type Payload struct {
	BatchID        uint64 `json:"batch_id"`
	TargetID       uint64 `json:"target_id"`
	Source         string `json:"source"`
	Version        string `json:"version"`
	Minimum        string `json:"minimum"`
	ManifestSHA256 string `json:"manifest_sha256"`
	Name           string `json:"name"`
	SHA256         string `json:"sha256"`
	Size           int64  `json:"size"`
}

func BatchSize(total int) int { return min(20, max(1, (total+4)/5)) }
func hashValid(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 32 && hex.EncodeToString(b) == s
}
func (p Payload) Validate() error {
	if p.BatchID == 0 || p.TargetID == 0 || !licenseproto.ValidReleaseName(p.Name) || !hashValid(p.ManifestSHA256) || !hashValid(p.SHA256) || p.Size <= 0 || p.Size > 8<<30 || Eligible(p.Source, p.Version, p.Minimum) != nil {
		return ErrPayload
	}
	return nil
}
func Decode(raw []byte) (Payload, error) {
	var p Payload
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if len(raw) > 4096 || d.Decode(&p) != nil || d.Decode(new(any)) != io.EOF || p.Validate() != nil {
		return p, ErrPayload
	}
	return p, nil
}
