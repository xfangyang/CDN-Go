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
	// M8: where the client is, what it looks like, and the WAF line of the request.
	httpVars = append(httpVars, "country", "province", "city", "isp", "layer", "http_fingerprint", "tls_fingerprint",
		"waf_log", "waf_action", "waf_module", "waf_library_id", "waf_rule_id", "waf_attack_type", "waf_location", "waf_snippet")
	// Bytes the slice subrequests took from the origin; $upstream_bytes_received only has the first.
	httpVars = append(httpVars, "slice_bytes")
	streamVars := []string{"node_id", "site_id", "stream_id", "user_id", "user_package_id", "config_version", "country", "province", "city", "isp", "layer"}
	core := `{"@timestamp":"$time_iso8601","request_id":"$request_id","node_id":"$cdn_node_id","l2_node_id":"$cdn_l2_node_id","site_id":"$cdn_site_id","user_id":"$cdn_user_id","user_package_id":"$cdn_user_package_id","config_version":"$cdn_config_version","worker_pid":"$pid","host":"$host","scheme":"$scheme","server_port":$server_port,"method":"$request_method","uri":"$cdn_uri","uri_path":"$uri","args":"$cdn_args","http_version":"$server_protocol","status":$status,"body_bytes_sent":$body_bytes_sent,"bytes_sent":$bytes_sent,"request_length":$request_length,"request_time":$request_time,"upstream_addr":"$upstream_addr","upstream_status":"$upstream_status","upstream_response_time":"$upstream_response_time","upstream_bytes_received":"$upstream_bytes_received","cache_status":"$upstream_cache_status","client_ip":"$remote_addr","country":"$cdn_country","province":"$cdn_province","city":"$cdn_city","isp":"$cdn_isp","asn":0,"tls_protocol":"$ssl_protocol","tls_cipher":"$ssl_cipher","tls_fingerprint":"$cdn_tls_fingerprint","http_fingerprint":"$cdn_http_fingerprint","layer":"$cdn_layer","referer":"$cdn_referer","user_agent":"$cdn_user_agent","blocked_by":"$cdn_blocked_by"`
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
	stream := `{"@timestamp":"$time_iso8601","node_id":"$cdn_node_id","stream_id":"$cdn_stream_id","user_id":"$cdn_user_id","user_package_id":"$cdn_user_package_id","config_version":"$cdn_config_version","worker_pid":"$pid","protocol":"$protocol","server_port":$server_port,"client_ip":"$remote_addr","country":"$cdn_country","province":"$cdn_province","city":"$cdn_city","isp":"$cdn_isp","layer":"$cdn_layer","bytes_sent":$bytes_sent,"bytes_received":$bytes_received,"session_time":$session_time,"upstream_addr":"$upstream_addr","upstream_bytes_received":"$upstream_bytes_received"}`
	return httpVars, streamVars, formats, stream
}

// wafLog is the line of waf.json; its fields are those of the cdn-waf data stream. / M8, §11.2
const wafLog = `{"@timestamp":"$time_iso8601","request_id":"$request_id","node_id":"$cdn_node_id","site_id":"$cdn_site_id","user_id":"$cdn_user_id","host":"$host","uri":"$cdn_uri","client_ip":"$remote_addr","action":"$cdn_waf_action","module":"$cdn_waf_module","library_id":"$cdn_waf_library_id","rule_id":"$cdn_waf_rule_id","attack_type":"$cdn_waf_attack_type","location":"$cdn_waf_location","snippet":"$cdn_waf_snippet","country":"$cdn_country","asn":0}`
