-- M3-05: preload all modules before private generation paths become inaccessible to workers.
local M = {}
function M.load(path, version, digest, page, runtime_home)
    local policy = require('cdn.policy')
    policy.load(path, version, digest, page)
    require('cdn.package_monitor').configure(policy)
    require('cdn.router')
    require('cdn.logger')
    require('cdn.metering')
    require('cdn.package_limit')
    require('cdn.metering_rpc')
    require('cdn.firewall_rpc')
    require('cdn.tls_guard')
    -- M7-04 (real node): cdn.tls_guard reads the client address with ngx.ssl in the ClientHello phase, and a
    -- worker cannot read the root-only runtime, so the module is loaded here while the master still can.
    if ngx.config.subsystem == 'http' then pcall(require, 'ngx.ssl') end
    require('cdn.cache')
    require('cdn.l2_select')
    require('cdn.l2')
    require('cdn.proxy')
    require('cdn.health')
    -- S8: these are required lazily from site locations; a worker cannot read the root-only runtime.
    require('cdn.acme')
    require('cdn.site_rules')
    -- M7-02: ACL and CC run in the access phase of every site location.
    require('cdn.cc.access')
    -- M7-08: the WAF runs after CC; libinjection is loaded here, while the master can read the runtime.
    local waf = require('cdn.waf.access')
    if ngx.config.subsystem == 'http' then waf.prepare(policy.value, runtime_home) end
end
function M.worker()
    require('cdn.metering').start()
    require('cdn.l2').start()
    require('cdn.health').start(require('cdn.policy').value)
end
return M
