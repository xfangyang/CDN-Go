// Package assets 保存内嵌服务资源；OpenAPI 不提供 HTTP 下载。 / Package assets embeds service resources; OpenAPI has no HTTP endpoint.
package assets

import _ "embed"

// OpenAPI 仅作为接口元信息，不向浏览器提供。 / OpenAPI is interface metadata only and is not served to browsers.
//
//go:embed openapi.yaml
var OpenAPI []byte
