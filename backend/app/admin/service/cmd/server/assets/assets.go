package assets

import "embed"

// Web 包含构建脚本复制的管理端和用户端产物。 / Web embeds admin and user build artifacts copied by the build script.
//
//go:embed all:web
var Web embed.FS

//go:embed openapi.yaml
var OpenApiData []byte

//go:embed rbac.rego
var OpaRbacRego []byte
