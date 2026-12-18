-- M7-08 / §9.14 "WAF 全局配置": how much one request may cost before the WAF refuses it. A request
-- over any limit is answered with 403 and the log says which limit it was (§10.8). The defaults are
-- the values the specification recommends.
local M = {}

M.DEFAULTS = {
    param_checks = 1024,      -- 单个参数检查数量: values sharing one parameter name
    request_checks = 4096,    -- 单次请求检查数量: every inspected value of a request
    detections = 8192,        -- 最多检测次数: runs of a detection module
    json_fields = 512,        -- JSON 字段和值数量
    json_total = 8192,        -- JSON 结构总数
    json_depth = 64,          -- JSON 嵌套层数
    json_item_bytes = 262144, -- JSON 单项文本大小
    json_body_bytes = 1048576, -- JSON 请求体大小
    form_fields = 128,        -- 表单字段和文件数量
    scan_bytes = 16777216,    -- 单次请求扫描大小
}

local UPPER = 2147483647

-- resolve checks a configured table and fills what it leaves out; an unknown or invalid value is an error.
function M.resolve(configured)
    local out = {}
    for name, value in pairs(M.DEFAULTS) do out[name] = value end
    if configured == nil then return out end
    assert(type(configured) == 'table', 'WAF_LIMITS_INVALID')
    for name, value in pairs(configured) do
        assert(M.DEFAULTS[name] ~= nil, 'WAF_LIMIT_UNKNOWN')
        assert(type(value) == 'number' and value % 1 == 0 and value >= 1 and value <= UPPER, 'WAF_LIMIT_INVALID')
        out[name] = value
    end
    return out
end

local Tracker = {}
Tracker.__index = Tracker

-- new starts the counters of one request.
function M.new(limits)
    return setmetatable({ limits = limits, items = 0, detections = 0, bytes = 0, form = 0, names = {} }, Tracker)
end

-- fail records the first limit that was passed and returns false, so a caller can `return`.
function Tracker:fail(name)
    if not self.exceeded then self.exceeded = name end
    return false
end

-- item counts one inspected value. `name` is the parameter it belongs to.
function Tracker:item(name, size)
    self.items = self.items + 1
    if self.items > self.limits.request_checks then return self:fail('request_checks') end
    self.bytes = self.bytes + size
    if self.bytes > self.limits.scan_bytes then return self:fail('scan_bytes') end
    if name then
        local seen = (self.names[name] or 0) + 1
        self.names[name] = seen
        if seen > self.limits.param_checks then return self:fail('param_checks') end
    end
    return true
end

function Tracker:detect()
    self.detections = self.detections + 1
    if self.detections > self.limits.detections then return self:fail('detections') end
    return true
end

-- field counts a form field or an uploaded file.
function Tracker:field()
    self.form = self.form + 1
    if self.form > self.limits.form_fields then return self:fail('form_fields') end
    return true
end

-- scan counts bytes that are read but not inspected value by value (a body, the head of a file).
function Tracker:scan(size)
    self.bytes = self.bytes + size
    if self.bytes > self.limits.scan_bytes then return self:fail('scan_bytes') end
    return true
end

return M
