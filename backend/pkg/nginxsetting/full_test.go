package nginxsetting

import (
	"cdn-go/pkg/configvalue"
	"encoding/json"
	"github.com/stretchr/testify/require"
	"testing"
)

// R-CFG-01 / U-047: validate every declared leaf, boundaries and presence separately.
func TestM309FullSchema(t *testing.T) {
	for _, f := range Fields {
		t.Run(f.Path, func(t *testing.T) {
			require.NoError(t, f.Check(f.Default))
			require.Error(t, f.Check([]byte("null")))
			require.Error(t, f.Check([]byte(`{}`)))
			if f.Kind == "integer" {
				require.NoError(t, f.Check(configvalue.Raw(f.Min)))
				require.NoError(t, f.Check(configvalue.Raw(f.Max)))
				require.Error(t, f.Check(configvalue.Raw(f.Max+1)))
				require.Error(t, f.Check([]byte(`1.0`)))
				require.Error(t, f.Check([]byte(`1e3`)))
				require.Error(t, f.Check(configvalue.Raw(f.Min-1)))
			}
		})
	}
	for _, v := range []string{`{"gzip_min_length":0,"gzip_vary":false,"keepalive_timeout":0,"server_header":"","proxy_max_temp_file_size":0}`, `{"proxy_connect_timeout":75,"stream":{"proxy_connect_timeout":75,"proxy_timeout":86400}}`, `{"proxy_cache_methods":["POST","GET","HEAD"],"proxy_next_upstream":["off"]}`} {
		_, e := Resolve(layer(t, v))
		require.NoError(t, e)
	}
	for _, v := range []string{`{"proxy_connect_timeout":76}`, `{"proxy_next_upstream":["off","error"]}`, `{"proxy_next_upstream":["non_idempotent"]}`, `{"proxy_cache_methods":["GET"]}`, `{"proxy_cache_methods":["GET","HEAD","HEAD"]}`, `{"server_header":"bad; add_header x y"}`, `{"default_type":"text/html; charset=utf-8"}`, `{"cache_dir":"/tmp/../etc"}`, `{"large_client_header_buffers":{"size_bytes":5000}}`, `{"stream":{"proxy_timeout":0}}`, `{"stream":null}`, `{"stream.proxy_timeout":10}`} {
		_, e := Resolve(layer(t, v))
		require.Error(t, e, v)
	}
	v, source, e := Fields.Resolve(layer(t, `{"large_client_header_buffers":{"count":8,"size_bytes":16384},"server_header":"global"}`), layer(t, `{"large_client_header_buffers":{"count":2},"server_header":""}`))
	require.NoError(t, e)
	require.Equal(t, 1, source["large_client_header_buffers.count"])
	require.Equal(t, 0, source["large_client_header_buffers.size_bytes"])
	var header string
	require.NoError(t, json.Unmarshal(v["server_header"], &header))
	require.Empty(t, header)
	patched, e := Fields.Patch(layer(t, `{"server_header":"x"}`), layer(t, `{"gzip_vary":false}`), []string{"server_header"})
	require.NoError(t, e)
	require.NotContains(t, patched, "server_header")
	require.Equal(t, "false", string(patched["gzip_vary"]))
	for _, remove := range [][]string{{"bad"}, {"gzip_vary", "gzip_vary"}, {"gzip_vary"}} {
		_, e = Fields.Patch(nil, layer(t, `{"gzip_vary":false}`), remove)
		require.Error(t, e)
	}
}
