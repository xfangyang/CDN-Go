-- M7-08 / §9.14, §10.8 / R-WAF-01, R-WAF-04: what the engine looks at in a request, how the mode of a
-- module decides, and what happens to a request that costs too much.
require('test.unit.lua_json')
local json = require('cjson.safe')
local engine = require('cdn.waf.engine')

-- A detector that finds an injection wherever the text says so, so these tests do not need libinjection.
local detector = {
    sqli = function(value) return value:find("' or '1'='1", 1, true) ~= nil end,
    xss = function(value) return value:find('<script', 1, true) ~= nil end,
}
local deps = { detector = detector, json_decode = function(text) return json.decode(text) end }

local function request(fields)
    local value = { path = '/index', headers = {}, method = 'GET' }
    for k, v in pairs(fields or {}) do value[k] = v end
    local body = value.body_text
    value.body = function(cap)
        if body == nil then return '' end
        if #body > cap then return nil, #body end
        return body, #body
    end
    if body and value.content_length == nil then value.content_length = #body end
    return value
end

local function run(fields, waf, section)
    return engine.inspect(engine.settings(waf or { enabled = true }), engine.limits(section), request(fields), deps)
end

local function only(modes)
    local out = {}
    for _, module in ipairs(engine.MODULES) do out[module.id] = 'disabled' end
    for id, mode in pairs(modes) do out[id] = mode end
    return { enabled = true, modules = out }
end

describe('M7-08 engine settings', function()
    it('R-WAF-01 switches every module on in protect mode unless the site says otherwise', function()
        local settings = engine.settings({ enabled = true })
        assert.are.equal(10, #settings.active)
        for _, entry in ipairs(settings.active) do assert.are.equal('protect', entry.mode) end
        local mixed = engine.settings({ enabled = true, modules = { sqli = 'observe', xss = 'disabled' } })
        assert.are.equal(9, #mixed.active)
        assert.are.equal('observe', mixed.active[1].mode)
        assert.are.equal('sqli', mixed.active[1].id)
    end)

    it('validates the site section and the global section', function()
        assert.has_no.errors(function() engine.validate({ enabled = false }) end)
        assert.has_error(function() engine.validate({ enabled = 'yes' }) end, 'WAF_INVALID')
        assert.has_error(function() engine.validate({ enabled = true, extra = 1 }) end, 'WAF_FIELD_UNKNOWN')
        assert.has_error(function() engine.validate({ enabled = true, modules = { nope = 'protect' } }) end, 'WAF_MODULE_UNKNOWN')
        assert.has_error(function() engine.validate({ enabled = true, modules = { sqli = 'block' } }) end, 'WAF_MODE_INVALID')
        assert.has_no.errors(function() engine.validate_global({ enabled = true, limits = { scan_bytes = 100 } }) end)
        assert.has_error(function() engine.validate_global({ enabled = true, limits = { nope = 1 } }) end, 'WAF_LIMIT_UNKNOWN')
        assert.has_error(function() engine.validate_global({ enabled = 1 }) end, 'FIREWALL_WAF_INVALID')
    end)

    it('says whether libinjection is needed', function()
        assert.is_false(engine.needs_detector(nil))
        assert.is_false(engine.needs_detector({ enabled = false }))
        assert.is_true(engine.needs_detector({ enabled = true }))
        assert.is_false(engine.needs_detector(only({ php_code = 'protect' })))
        assert.is_true(engine.needs_detector(only({ xss = 'observe' })))
    end)
end)

describe('M7-08 engine inspection', function()
    it('R-WAF-04 blocks a protected hit and describes it for the log', function()
        local result = run({ query = "id=1' or '1'='1&b=2" })
        assert.are.equal('block', result.action)
        local event = result.events[1]
        assert.are.equal('sqli', event.module)
        assert.are.equal('sql_injection', event.attack)
        assert.are.equal('arg:id', event.location)
        assert.are.equal('block', event.action)
        assert.are.equal("1' or '1'='1", event.snippet)
    end)

    it('lets a clean request pass without any event', function()
        local result = run({ path = '/shop/items', query = 'q=shoes&page=2', headers = { ['user-agent'] = 'Mozilla/5.0' } })
        assert.are.equal('pass', result.action)
        assert.are.same({}, result.events)
        assert.is_true(result.items > 0)
    end)

    it('R-WAF-03 a module in observe mode records the hit and does not block', function()
        local result = run({ query = "id=1' or '1'='1" }, only({ sqli = 'observe' }))
        assert.are.equal('observe', result.action)
        assert.are.equal('observe', result.events[1].action)
    end)

    it('goes on after an observed hit and blocks on a protected one', function()
        local result = run({ query = "a=1' or '1'='1&b=%3Cscript%3E" }, only({ sqli = 'observe', xss = 'protect' }))
        assert.are.equal('block', result.action)
        assert.are.equal(2, #result.events)
        assert.are.equal('sqli', result.events[1].module)
        assert.are.equal('observe', result.events[1].action)
        assert.are.equal('xss', result.events[2].module)
    end)

    it('does not run a module that is disabled, and records a module once per request', function()
        assert.are.equal('pass', run({ query = "id=1' or '1'='1" }, only({ xss = 'protect' })).action)
        local result = run({ query = "a=1' or '1'='1&b=1' or '1'='1&c=1' or '1'='1" }, only({ sqli = 'observe' }))
        assert.are.equal(1, #result.events)
    end)

    it('treats a failure of the detector as a hit of that module', function()
        local failing = { detector = { sqli = function() return nil, 'libinjection detection failed' end, xss = function() return false end },
            json_decode = deps.json_decode }
        local result = engine.inspect(engine.settings(only({ sqli = 'protect' })), engine.limits(nil),
            request({ query = 'a=1' }), failing)
        assert.are.equal('block', result.action)
        assert.are.equal('detector_error', result.events[1].attack)
        assert.are.equal('libinjection detection failed', result.events[1].snippet)
    end)

    it('does not look clean when the library is missing: a module that needs it reports an error', function()
        local result = engine.inspect(engine.settings(only({ sqli = 'protect' })), engine.limits(nil),
            request({ query = 'a=1' }), { json_decode = deps.json_decode })
        assert.are.equal('block', result.action)
        assert.are.equal('detector_error', result.events[1].attack)
        assert.are.equal('libinjection unavailable', result.events[1].snippet)
    end)

    it('looks at the path, the names of parameters, cookies and headers', function()
        assert.are.equal('path', run({ path = '/a/../../etc/passwd' }).events[1].location)
        assert.are.equal('arg:<script>', run({ query = '%3Cscript%3E=1' }).events[1].location)
        local cookie = run({ headers = { cookie = "sid=abc; theme=1' or '1'='1" } })
        assert.are.equal('cookie:theme', cookie.events[1].location)
        local header = run({ headers = { ['x-forwarded-for'] = "1' or '1'='1", ['user-agent'] = 'ok' } })
        assert.are.equal('header:x-forwarded-for', header.events[1].location)
        local multiple = run({ headers = { ['x-a'] = { 'fine', '${jndi:ldap://x/a}' } } })
        assert.are.equal('java_code', multiple.events[1].module)
    end)

    it('does not read what is no input: credentials, sizes and browser hints', function()
        local result = run({ headers = { authorization = "Basic ' or '1'='1", ['content-length'] = "1' or '1'='1",
            ['sec-ch-ua'] = "1' or '1'='1", connection = '<script', ['accept-encoding'] = '<script' } })
        assert.are.equal('pass', result.action)
    end)

    it('reads an urlencoded body field by field', function()
        local result = run({ method = 'POST', content_type = 'application/x-www-form-urlencoded',
            body_text = "name=bob&comment=1%27+or+%271%27%3D%271" })
        assert.are.equal('form:comment', result.events[1].location)
        assert.are.equal('sqli', result.events[1].module)
    end)

    it('reads a JSON body by key and value, with the path of the member in the location', function()
        local result = run({ method = 'POST', content_type = 'application/json; charset=utf-8',
            body_text = '{"user":{"name":"bob","notes":["fine","<script>x"]},"n":1,"ok":true}' })
        assert.are.equal('json:.user.notes[2]', result.events[1].location)
        assert.are.equal('xss', result.events[1].module)
        local key = run({ method = 'POST', content_type = 'application/json', body_text = '{"<script>":1}' })
        assert.are.equal('json:.<script>', key.events[1].location)
        assert.are.equal('pass', run({ method = 'POST', content_type = 'application/json', body_text = '{"a":[1,2,{"b":null}]}' }).action)
    end)

    it('reads a JSON body that is not JSON as the text it is', function()
        local result = run({ method = 'POST', content_type = 'application/json', body_text = "{'a': 1' or '1'='1" })
        assert.are.equal('body', result.events[1].location)
    end)

    it('reads the head of a binary body for the serialization modules and lets a large upload pass unread', function()
        local stream = '\172\237\0\5sr\0:org.apache.commons.collections.functors.InvokerTransformer'
        local result = run({ method = 'POST', content_type = 'application/x-java-serialized-object', body_text = stream })
        assert.are.equal('java_deserialization', result.events[1].module)
        assert.are.equal('pass', run({ method = 'POST', content_type = 'application/octet-stream', body_text = "x' or '1'='1" }).action)
        local big = run({ method = 'POST', content_type = 'application/octet-stream', content_length = 99999999 })
        assert.are.equal('pass', big.action)
    end)

    it('inspects a request that has no body reader', function()
        local value = request({ query = 'a=1' })
        value.body = nil
        local result = engine.inspect(engine.settings({ enabled = true }), engine.limits(nil), value, deps)
        assert.are.equal('pass', result.action)
    end)

    it('reads a text body whole and skips binary content types', function()
        local text = run({ method = 'POST', content_type = 'text/plain', body_text = '<script>alert(1)' })
        assert.are.equal('body', text.events[1].location)
        -- Markup is what XML is made of: the XSS module leaves it alone, the other modules do not.
        assert.are.equal('pass', run({ method = 'POST', content_type = 'application/xml', body_text = '<a><script>x</a>' }).action)
        assert.are.equal('pass', run({ method = 'POST', content_type = 'application/soap+xml', body_text = '<a><script>x</a>' }).action)
        assert.are.equal('sqli', run({ method = 'POST', content_type = 'text/xml', body_text = "<a>1' or '1'='1</a>" }).events[1].module)
        assert.are.equal('pass', run({ method = 'POST', content_type = 'image/png', body_text = '<script>' }).action)
        assert.are.equal('pass', run({ method = 'POST', content_type = 'application/octet-stream', body_text = '<script>' }).action)
    end)

    describe('multipart', function()
        local function part(name, filename, content)
            local head = 'Content-Disposition: form-data; name="' .. name .. '"'
            if filename then head = head .. '; filename="' .. filename .. '"\r\nContent-Type: application/octet-stream' end
            return '--XyZ\r\n' .. head .. '\r\n\r\n' .. content .. '\r\n'
        end
        local function multipart(...) return table.concat({ ... }) .. '--XyZ--\r\n' end
        local type = 'multipart/form-data; boundary=XyZ'

        it('reads the fields, the file names and the head of every file', function()
            local result = run({ method = 'POST', content_type = type, body_text = multipart(
                part('title', nil, 'a holiday'), part('doc', 'photo.jpg', 'JPEGDATA')) })
            assert.are.equal('pass', result.action)
            local name = run({ method = 'POST', content_type = type, body_text = multipart(part('f', 'shell.php', 'x')) })
            assert.are.equal('file_upload', name.events[1].module)
            assert.are.equal('file:f', name.events[1].location)
            local head = run({ method = 'POST', content_type = type, body_text = multipart(part('f', 'a.png', 'GIF89a<?php evil ?>')) })
            assert.are.equal('file_upload', head.events[1].module)
            local field = run({ method = 'POST', content_type = type, body_text = multipart(part('bio', nil, '<script>x')) })
            assert.are.equal('form:bio', field.events[1].location)
        end)

        it('does not read the body of a file beyond its head', function()
            local filler = string.rep('x', 5000) .. "' or '1'='1"
            local result = run({ method = 'POST', content_type = type, body_text = multipart(part('f', 'big.bin', filler)) })
            assert.are.equal('pass', result.action)
        end)

        it('reads an empty part and a part without a trailing line break', function()
            local result = run({ method = 'POST', content_type = type, body_text = multipart(part('a', nil, ''), part('b', nil, 'ok')) })
            assert.are.equal('pass', result.action)
            local open = '--XyZ\r\nContent-Disposition: form-data; name="c"\r\n\r\n<script>x'
            assert.are.equal('block', run({ method = 'POST', content_type = type, body_text = open }).action)
        end)

        it('reads a body without a usable boundary as text', function()
            local result = run({ method = 'POST', content_type = 'multipart/form-data', body_text = '<script>x' })
            assert.are.equal('body', result.events[1].location)
        end)
    end)

    it('cuts the snippet of the log at 256 bytes without splitting a character', function()
        local text = string.rep('a', 255) .. '\228\184\173' .. 'tail'
        local cut = engine.snippet(text)
        assert.are.equal(255, #cut)
        assert.are.equal(256, #engine.snippet(string.rep('a', 300)))
        assert.are.equal('short', engine.snippet('short'))
        local result = run({ query = 'a=' .. string.rep('x', 400) .. "' or '1'='1" }, only({ java_code = 'protect', sqli = 'protect' }))
        assert.is_true(#(result.events[1] and result.events[1].snippet or '') <= 256)
    end)
end)

describe('M7-08 engine limits', function()
    local function limited(limits, fields, waf)
        local result = run(fields, waf, { enabled = true, limits = limits })
        return result
    end

    local function exceeded(result, name)
        assert.are.equal('block', result.action)
        local event = result.events[#result.events]
        assert.are.equal('limits', event.module)
        assert.are.equal('limit_exceeded', event.attack)
        assert.are.equal(name, event.reason)
        assert.are.equal('block', event.action)
    end

    it('R-WAF-04 refuses a request with more values than allowed, even when every module only observes', function()
        exceeded(limited({ request_checks = 3 }, { query = 'a=1&b=2&c=3&d=4' }, only({ sqli = 'observe' })), 'request_checks')
    end)
    it('refuses more values under one name than allowed', function()
        exceeded(limited({ param_checks = 2 }, { query = 'a=1&a=2&a=3' }), 'param_checks')
        assert.are.equal('pass', limited({ param_checks = 2 }, { query = 'a=1&b=2&c=3&d=4' }).action)
    end)
    it('refuses more runs of the modules than allowed', function()
        exceeded(limited({ detections = 5 }, { query = 'a=1&b=2' }), 'detections')
    end)
    it('refuses a body that is larger than the scan size, by its length and by what it holds', function()
        exceeded(limited({ scan_bytes = 100 }, { method = 'POST', content_type = 'text/plain', body_text = string.rep('a', 101) }), 'scan_bytes')
        exceeded(limited({ scan_bytes = 100 }, { method = 'POST', content_type = 'text/plain', content_length = 99999,
            body_text = nil }), 'scan_bytes')
        exceeded(limited({ scan_bytes = 100 }, { query = 'a=' .. string.rep('b', 150) }), 'scan_bytes')
    end)
    it('refuses a body of unknown length that turns out to be too large', function()
        local fields = { method = 'POST', content_type = 'text/plain', body_text = string.rep('a', 200), content_length = false }
        fields.content_length = nil
        local value = request(fields)
        value.content_length = nil
        local result = engine.inspect(engine.settings({ enabled = true }), engine.limits({ enabled = true, limits = { scan_bytes = 100 } }), value, deps)
        exceeded(result, 'scan_bytes')
    end)
    it('refuses more form fields and files than allowed', function()
        exceeded(limited({ form_fields = 2 }, { method = 'POST', content_type = 'application/x-www-form-urlencoded',
            body_text = 'a=1&b=2&c=3' }), 'form_fields')
        local parts = '--B\r\nContent-Disposition: form-data; name="a"\r\n\r\n1\r\n--B\r\nContent-Disposition: form-data; name="b"\r\n\r\n2\r\n--B--'
        exceeded(limited({ form_fields = 1 }, { method = 'POST', content_type = 'multipart/form-data; boundary=B', body_text = parts }), 'form_fields')
    end)
    it('refuses a JSON body over the limits of size, depth, members and structure', function()
        local post = function(limits, text) return limited(limits, { method = 'POST', content_type = 'application/json', body_text = text }) end
        exceeded(post({ json_body_bytes = 10 }, '{"a":"0123456789"}'), 'json_body_bytes')
        exceeded(post({ json_depth = 2 }, '{"a":{"b":{"c":1}}}'), 'json_depth')
        exceeded(post({ json_fields = 3 }, '{"a":1,"b":2}'), 'json_fields')
        exceeded(post({ json_total = 3 }, '{"a":[1,2,3]}'), 'json_total')
        exceeded(post({ json_item_bytes = 4 }, '{"a":"12345"}'), 'json_item_bytes')
        assert.are.equal('pass', post({ json_depth = 3 }, '{"a":{"b":1}}').action)
    end)
    it('refuses a JSON body the decoder found too deeply nested', function()
        local failing = { detector = detector, json_decode = function() return nil, 'Found too many nested data structures (3) at character 4' end }
        local result = engine.inspect(engine.settings({ enabled = true }), engine.limits(nil),
            request({ method = 'POST', content_type = 'application/json', body_text = '[[[1]]]' }), failing)
        exceeded(result, 'json_depth')
    end)
    it('stops at the limit: nothing after it is looked at', function()
        local result = limited({ request_checks = 1 }, { query = "a=1&b=1' or '1'='1" })
        assert.are.equal(1, #result.events)
        assert.are.equal('limits', result.events[1].module)
    end)
end)

describe('M7-08 engine cost', function()
    it('runs a module once per value it looks at', function()
        local calls = 0
        local counting = { sqli = function() calls = calls + 1; return false end, xss = function() calls = calls + 1; return false end }
        local result = engine.inspect(engine.settings(only({ sqli = 'protect', xss = 'protect' })), engine.limits(nil),
            request({ query = 'a=1&b=2' }), { detector = counting, json_decode = deps.json_decode })
        assert.are.equal('pass', result.action)
        -- The path, two names and two values: xss looks at all five, sqli at the four parameters.
        assert.are.equal(9, calls)
        assert.are.equal(9, result.detections)
    end)
end)
