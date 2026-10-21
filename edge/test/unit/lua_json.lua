-- Host unit tests use the already pinned dkjson; real OpenResty integration uses native cjson.safe.
local json = require('dkjson')
if not pcall(require, 'cjson.safe') then
    package.preload['cjson.safe'] = function()
        return { encode = json.encode, decode = function(raw) local value = json.decode(raw); return value end }
    end
end
return true
