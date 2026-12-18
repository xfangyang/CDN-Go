// Package wafseed carries the preset WAF rule library "已知漏洞防护". The source of truth is
// edge/seed/waf-builtin.json (the subscription format of docs/specs/waf-rule-schema.md);
// go run ./tools/edgeassets copies it into seed_gen.go so the master binary needs no file at run
// time. The release ships newer rules by shipping a new binary. / §9.14
package wafseed

// BuiltinCode is the code of the preset library.
const BuiltinCode = "KNOWN_VULNS"

// BuiltinName is the name the preset library carries.
const BuiltinName = "已知漏洞防护"

// BuiltinJSON is the preset rules as a subscription document.
func BuiltinJSON() []byte { return []byte(builtinJSON) }
