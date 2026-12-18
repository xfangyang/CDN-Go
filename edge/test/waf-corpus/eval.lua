-- M7-11 / §10.8: measures the built-in WAF on the sample corpus. Every attack sample says which
-- module should catch it; every ordinary sample must pass. The real libinjection is loaded through
-- the binding the node uses. Run through `make waf-eval` (scripts/waf-eval.sh builds the library).
--
--   luajit test/waf-corpus/eval.lua --library <libinjection.so.4> [--check] [--verbose] [--write-baseline]
--
-- --check         exit 1 when a rate fell below the committed baseline
-- --acceptance    exit 1 when a target of §10.8 is missed (M7 acceptance)
-- --verbose       list every sample that was missed or wrongly caught
-- --write-baseline  write the current rates to baseline.json
local engine = require('cdn.waf.engine')
local libinjection = require('cdn.waf.libinjection')
local common = require('cdn.waf.common')

local json
do
    local ok, cjson = pcall(require, 'cjson.safe')
    if ok then json = cjson else json = require('dkjson') end
end

-- Targets of §10.8: SQL injection and XSS detection, and false positives on ordinary traffic.
local TARGETS = { sqli = 90, xss = 90 }
local MAX_FALSE_POSITIVE_PERCENT = 0.5

local options = { check = false, verbose = false, write = false, acceptance = false }
do
    local i = 1
    while arg[i] do
        local value = arg[i]
        if value == '--library' then
            options.library = arg[i + 1]
            i = i + 1
        elseif value == '--check' then options.check = true
        elseif value == '--verbose' then options.verbose = true
        elseif value == '--write-baseline' then options.write = true
        elseif value == '--acceptance' then options.acceptance = true
        else
            io.stderr:write('unknown option ', value, '\n')
            os.exit(2)
        end
        i = i + 1
    end
end
assert(options.library, 'WAF_EVAL_LIBRARY_REQUIRED')

local root = arg[0]:match('^(.*)/[^/]*$') or '.'

local function read(path)
    local file = assert(io.open(path, 'rb'))
    local text = file:read('*a')
    file:close()
    return text
end

local function list(directory)
    local names = {}
    local pipe = assert(io.popen('ls "' .. directory .. '"'))
    for name in pipe:lines() do
        if name:match('%.json$') and name ~= 'baseline.json' then names[#names + 1] = name end
    end
    pipe:close()
    table.sort(names)
    return names
end

local function load(directory)
    local samples = {}
    for _, name in ipairs(list(directory)) do
        local decoded = assert(json.decode(read(directory .. '/' .. name)), name)
        for _, sample in ipairs(decoded) do
            sample.file = name
            samples[#samples + 1] = sample
        end
    end
    return samples
end

-- wire writes a value the way a browser would send it in a query string or a form, unless the
-- sample is already written as it travels (`encoded`).
local function wire(sample, value)
    if sample.encoded then return value end
    return (value:gsub('[^%w%-%._~]', function(c) return string.format('%%%02X', c:byte()) end))
end

local function value_of(sample)
    if sample.value_b64 then return common.base64(sample.value_b64, 8 * 1024 * 1024) end
    return sample.value
end

local function multipart(sample, value)
    local boundary = 'WafEvalBoundary'
    local head = 'Content-Disposition: form-data; name="' .. (sample.name or 'f') .. '"; filename="'
        .. sample.filename .. '"\r\nContent-Type: application/octet-stream'
    return 'multipart/form-data; boundary=' .. boundary,
        '--' .. boundary .. '\r\n' .. head .. '\r\n\r\n' .. value .. '\r\n--' .. boundary .. '--\r\n'
end

-- request builds what Nginx would hand the engine for a sample.
local function request(sample)
    local value = value_of(sample)
    local out = { path = '/', headers = {}, method = 'GET' }
    local kind = sample.kind
    if kind == 'arg' then
        out.query = (sample.name or 'q') .. '=' .. wire(sample, value)
    elseif kind == 'path' then
        out.path = value
    elseif kind == 'header' then
        out.headers[sample.name] = value
    elseif kind == 'cookie' then
        out.headers.cookie = sample.name .. '=' .. value
    else
        local body, content_type = value, sample.content_type or 'text/plain'
        if kind == 'form' then
            content_type = 'application/x-www-form-urlencoded'
            body = (sample.name or 'f') .. '=' .. wire(sample, value)
        elseif kind == 'json' then
            content_type = 'application/json'
        elseif kind == 'file' then
            content_type, body = multipart(sample, value)
        end
        out.method, out.content_type, out.content_length = 'POST', content_type, #body
        out.body = function(cap)
            if #body > cap then return nil, #body end
            return body, #body
        end
    end
    return out
end

local detector = assert(libinjection.load(options.library))
local deps = { detector = detector, json_decode = function(text) return json.decode(text) end }
local limits = engine.limits(nil)

-- Every module is also run alone: the engine stops at the first protected hit, so with all modules on,
-- a module that overlaps with an earlier one (an `/etc/passwd` is both file inclusion and a command
-- argument) would never be shown to look at the value.
local settings = engine.settings({ enabled = true })
local alone = {}
for _, module in ipairs(engine.MODULES) do
    local modes = {}
    for _, other in ipairs(engine.MODULES) do modes[other.id] = other.id == module.id and 'protect' or 'disabled' end
    alone[module.id] = engine.settings({ enabled = true, modules = modes })
end

local function inspect(sample, only)
    local result = engine.inspect(only and alone[only] or settings, limits, request(sample), deps)
    local modules = {}
    for _, event in ipairs(result.events) do modules[event.module] = true end
    return modules, result.events
end

local function percent(part, whole)
    if whole == 0 then return 0 end
    return part * 100 / whole
end

-- Attacks.
local attacks = load(root .. '/attack')
local per_module, order = {}, {}
for _, module in ipairs(engine.MODULES) do
    per_module[module.id] = { total = 0, caught = 0, any = 0, missed = {} }
    order[#order + 1] = module.id
end
for _, sample in ipairs(attacks) do
    local row = assert(per_module[sample.module], 'unknown module ' .. tostring(sample.module))
    row.total = row.total + 1
    if inspect(sample, sample.module)[sample.module] then row.caught = row.caught + 1
    else row.missed[#row.missed + 1] = sample.id end
    if next((inspect(sample))) then row.any = row.any + 1 end
end

-- Ordinary traffic.
local benign = load(root .. '/benign')
local false_positives = {}
for _, sample in ipairs(benign) do
    local modules, events = inspect(sample)
    if next(modules) then
        local names = {}
        for name in pairs(modules) do names[#names + 1] = name end
        table.sort(names)
        false_positives[#false_positives + 1] = {
            id = sample.id, modules = table.concat(names, ','), snippet = events[1] and events[1].snippet or '',
        }
    end
end

-- Report.
print(string.format('%-22s %7s %7s %8s %8s', 'module', 'samples', 'caught', 'alone', 'all on'))
for _, id in ipairs(order) do
    local row = per_module[id]
    print(string.format('%-22s %7d %7d %7.1f%% %7.1f%%', id, row.total, row.caught,
        percent(row.caught, row.total), percent(row.any, row.total)))
end
local false_rate = percent(#false_positives, #benign)
print(string.format('\nordinary samples: %d, wrongly caught: %d (%.2f%%)', #benign, #false_positives, false_rate))
for _, item in ipairs(false_positives) do
    print(string.format('  false positive %s by %s: %s', item.id, item.modules, (item.snippet:gsub('%c', ' '):sub(1, 80))))
end
if options.verbose then
    for _, id in ipairs(order) do
        if #per_module[id].missed > 0 then print('missed ' .. id .. ': ' .. table.concat(per_module[id].missed, ' ')) end
    end
end

-- Baseline: the rates last accepted. A change may not fall below them; the targets of §10.8 are
-- reported next to them and are what M7 is accepted on (--acceptance).
local baseline_path = root .. '/baseline.json'
local rates = {}
for _, id in ipairs(order) do
    local row = per_module[id]
    rates[id] = math.floor(percent(row.caught, row.total) * 10) / 10
end
local function rounded_false_rate() return math.ceil(false_rate * 100) / 100 end
if options.write then
    local lines = {}
    for _, id in ipairs(order) do lines[#lines + 1] = string.format('    "%s": %.1f', id, rates[id]) end
    local file = assert(io.open(baseline_path, 'wb'))
    file:write('{\n  "detection_percent": {\n', table.concat(lines, ',\n'), '\n  },\n',
        string.format('  "false_positive_percent": %.2f\n}\n', rounded_false_rate()))
    file:close()
    print('baseline written to ' .. baseline_path)
end

local unmet, regressions = {}, {}
for _, id in ipairs(order) do
    local target = TARGETS[id]
    if target and rates[id] < target then unmet[#unmet + 1] = string.format('%s detection %.1f%% is below %d%%', id, rates[id], target) end
end
if false_rate > MAX_FALSE_POSITIVE_PERCENT then
    unmet[#unmet + 1] = string.format('false positives %.2f%% are above %.1f%%', false_rate, MAX_FALSE_POSITIVE_PERCENT)
end
local ok, baseline = pcall(function() return json.decode(read(baseline_path)) end)
if ok and baseline then
    for id, floor in pairs(baseline.detection_percent or {}) do
        if rates[id] and rates[id] < floor then
            regressions[#regressions + 1] = string.format('%s detection %.1f%% fell below the baseline %.1f%%', id, rates[id], floor)
        end
    end
    local ceiling = baseline.false_positive_percent
    if ceiling and false_rate > ceiling then
        regressions[#regressions + 1] = string.format('false positives %.2f%% rose above the baseline %.2f%%', false_rate, ceiling)
    end
end
for _, line in ipairs(unmet) do print('TARGET NOT MET: ' .. line) end
for _, line in ipairs(regressions) do print('FAIL: ' .. line) end
if options.check and #regressions > 0 then os.exit(1) end
if options.acceptance and #unmet > 0 then os.exit(1) end
