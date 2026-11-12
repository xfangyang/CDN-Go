package render

type logFormat struct {
	Mask           int
	Core, Optional string
}

// Native escape=json handles every dynamic string; header objects are encoded strings in the raw frame.
// M3-10 Filebeat decodes *_headers_json to the ES flattened *_headers fields. / U-043.
func logging() ([]string, []string, []logFormat, string) {
	httpVars := []string{"node_id", "site_id", "stream_id", "user_id", "user_package_id", "config_version", "log_mask", "uri", "args", "referer", "user_agent", "blocked_by", "req_headers_json", "resp_headers_json", "req_body"}
	httpVars = append(httpVars, "l2_node_id", "proxy_scheme", "proxy_target", "proxy_host", "proxy_sni", "l1_identity", "client_ip", "request_method", "cache_key", "cache_bypass", "hop_cache_bypass", "package_connection_key")
	httpVars = append(httpVars, "metering_resource", "metering_reservation")
	streamVars := []string{"node_id", "site_id", "stream_id", "user_id", "user_package_id", "config_version"}
	core := `{"@timestamp":"$time_iso8601","request_id":"$request_id","node_id":"$cdn_node_id","l2_node_id":"$cdn_l2_node_id","site_id":"$cdn_site_id","user_id":"$cdn_user_id","user_package_id":"$cdn_user_package_id","config_version":"$cdn_config_version","worker_pid":"$pid","host":"$host","scheme":"$scheme","server_port":$server_port,"method":"$request_method","uri":"$cdn_uri","uri_path":"$uri","args":"$cdn_args","http_version":"$server_protocol","status":$status,"body_bytes_sent":$body_bytes_sent,"bytes_sent":$bytes_sent,"request_length":$request_length,"request_time":$request_time,"upstream_addr":"$upstream_addr","upstream_status":"$upstream_status","upstream_response_time":"$upstream_response_time","upstream_bytes_received":"$upstream_bytes_received","cache_status":"$upstream_cache_status","client_ip":"$remote_addr","country":"未知","province":"未知","city":"未知","isp":"未知","asn":0,"tls_protocol":"$ssl_protocol","tls_cipher":"$ssl_cipher","tls_fingerprint":"","referer":"$cdn_referer","user_agent":"$cdn_user_agent","blocked_by":"$cdn_blocked_by"`
	formats := make([]logFormat, 0, 8)
	for mask := 0; mask < 8; mask++ {
		extra := ""
		for bit, key := range []string{"req_headers_json", "resp_headers_json", "req_body"} {
			if mask&(1<<bit) != 0 {
				extra += `,"` + key + `":"$cdn_` + key + `"`
			}
		}
		formats = append(formats, logFormat{mask, core, extra})
	}
	stream := `{"@timestamp":"$time_iso8601","node_id":"$cdn_node_id","stream_id":"$cdn_stream_id","user_id":"$cdn_user_id","user_package_id":"$cdn_user_package_id","config_version":"$cdn_config_version","worker_pid":"$pid","protocol":"$protocol","server_port":$server_port,"client_ip":"$remote_addr","bytes_sent":$bytes_sent,"bytes_received":$bytes_received,"session_time":$session_time,"upstream_addr":"$upstream_addr","upstream_bytes_received":"$upstream_bytes_received"}`
	return httpVars, streamVars, formats, stream
}
