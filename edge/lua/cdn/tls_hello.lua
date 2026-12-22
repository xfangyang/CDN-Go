-- M8 (§10, R-CC-02, R-CC-06): the ClientHello phase of every TLS listener. It remembers the JA3
-- fingerprint of the connection (ngx.ctx of the handshake is inherited by its requests) and then runs
-- the handshake flood protection when the firewall settings ask for one. A runtime that cannot give
-- the fingerprint leaves it empty and never refuses the handshake.
local fingerprint = require('cdn.fingerprint')
local guard = require('cdn.tls_guard')
local M = {}

function M.hello(limit)
    local ok, raw, hash = pcall(fingerprint.capture)
    if ok and raw then ngx.ctx.cdn_tls_fingerprint = hash end
    if limit then return guard.hello() end
end

return M
