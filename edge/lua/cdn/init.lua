-- M3-05: preload all modules before private generation paths become inaccessible to workers.
local M = {}
function M.load(path, version, digest, page)
    require('cdn.policy').load(path, version, digest, page)
    require('cdn.router')
    require('cdn.logger')
    require('cdn.metering')
    require('cdn.metering_rpc')
end
function M.worker() require('cdn.metering').start() end
return M
