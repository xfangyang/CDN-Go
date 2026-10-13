package server

import "os"

// R-LIC-10：默认构建无法开启 HTTP；开发构建还须显式环境开关。 / Release builds cannot enable insecure HTTP.
func insecureClientHTTP() bool {
	return developmentBuild && os.Getenv("CDN_LICENSE_ENV") == "development" && os.Getenv("CDN_LICENSE_ALLOW_INSECURE_HTTP") == "true"
}
