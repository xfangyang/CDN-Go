-- M7-11 / §10.8: the corpus the evaluation reads is well formed, so that a typo cannot make a sample
-- silently disappear from the measurement.
require('test.unit.lua_json')
local json = require('cjson.safe')
local engine = require('cdn.waf.engine')

local KINDS = { arg = true, form = true, cookie = true, header = true, path = true, body = true, json = true, file = true }

local function read(path)
    local file = assert(io.open(path, 'rb'))
    local text = file:read('*a')
    file:close()
    return text
end

local function files(directory)
    local names = {}
    local pipe = assert(io.popen('ls ' .. directory))
    for name in pipe:lines() do
        if name:match('%.json$') then names[#names + 1] = name end
    end
    pipe:close()
    return names
end

local function check(directory, expected_module)
    local seen, count = {}, 0
    for _, name in ipairs(files(directory)) do
        local samples = assert(json.decode(read(directory .. '/' .. name)), name)
        for _, sample in ipairs(samples) do
            count = count + 1
            local where = name .. ' ' .. tostring(sample.id)
            assert.is_string(sample.id, where)
            assert.is_nil(seen[sample.id], 'duplicate id ' .. sample.id)
            seen[sample.id] = true
            assert.is_truthy(KINDS[sample.kind], where .. ' has an unknown kind')
            assert.is_true(sample.value ~= nil or sample.value_b64 ~= nil, where .. ' has no value')
            if sample.kind == 'header' or sample.kind == 'cookie' then assert.is_string(sample.name, where) end
            if sample.kind == 'file' then assert.is_string(sample.filename, where) end
            if expected_module then
                assert.is_truthy(engine.BY_ID[sample.module], where .. ' names an unknown module')
                assert.are.equal(sample.module .. '.json', name, where .. ' is in the wrong file')
            end
        end
    end
    return count
end

describe('M7-11 corpus', function()
    it('has well-formed attack samples for every module, and enough of them to measure with', function()
        local count = check('test/waf-corpus/attack', true)
        assert.is_true(count >= 400, 'attack samples: ' .. count)
        for _, module in ipairs(engine.MODULES) do
            assert.is_true(#files('test/waf-corpus/attack') >= 10)
            local samples = json.decode(read('test/waf-corpus/attack/' .. module.id .. '.json'))
            assert.is_true(#samples >= 10, module.id .. ' has too few samples')
        end
    end)

    it('has well-formed ordinary samples, enough for 0.5% to mean something', function()
        local count = check('test/waf-corpus/benign', false)
        assert.is_true(count >= 400, 'ordinary samples: ' .. count)
    end)

    it('keeps a baseline for every module', function()
        local baseline = json.decode(read('test/waf-corpus/baseline.json'))
        for _, module in ipairs(engine.MODULES) do
            assert.is_number(baseline.detection_percent[module.id], module.id)
        end
        assert.is_number(baseline.false_positive_percent)
    end)
end)
