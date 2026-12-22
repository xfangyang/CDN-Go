-- M7-09 / §9.14: the WAF rule libraries and the site's allow rules. Pure functions: the request
-- facts, the clock and the regex backend are passed in, so busted runs them without Nginx.
-- The Go reference is biz.MatchWAFRule; both are held to edge/test/fixtures/waf-rules.json.
-- Format: docs/specs/waf-rule-schema.md. / R-WAF-01, R-WAF-03
--
-- A rule is `{id, name, enable, action, action_config, matcher_groups}`; its groups are "or",
-- the conditions of a group "and". Libraries are walked in the site's order, rules in library
-- order. `pass` ends all WAF checking, `observe` only records, `protect` answers and stops.
local matcher = require('cdn.cc.matcher')

local M = {}

local FIELDS = {
    host = true, scheme = true, method = true, uri = true, path = true, header = 'key', arg = 'key', cookie = 'key',
    body = true, ip = true, country = true, province = true, city = true, isp = true, asn = true,
    tls_fingerprint = true, date = true, time = true, weekday = true,
}
local OPS = {
    eq = true, ne = true, contains = true, not_contains = true, prefix = true, suffix = true, regex = true,
    not_regex = true, exists = true, not_exists = true, gt = true, lt = true, ['in'] = true, in_cidr = true,
}
local ACTIONS = { pass = true, observe = true, protect = true }
local STATUSES = { [403] = true, [404] = true, [444] = true, [301] = true, [302] = true, [307] = true }
local TRANSFORMS = { lower = true, url_decode = true, length = true }
-- The negated operators hold when no value satisfies the positive one.
local NEGATED = { ne = true, not_contains = true, not_regex = true }

M.MAX_RULES = 5000

-- validate_rule asserts the shape of one rule as the master delivers it. The master has already
-- checked the values; a node that finds a malformed rule refuses the configuration.
function M.validate_rule(rule)
    assert(type(rule) == 'table' and type(rule.id) == 'string' and #rule.id >= 1 and #rule.id <= 64
        and type(rule.name) == 'string' and ACTIONS[rule.action] and (rule.enable == nil or type(rule.enable) == 'boolean'),
        'WAF_RULE_INVALID')
    local config = rule.action_config
    assert(config == nil or (type(config) == 'table'
        and (config.status == nil or STATUSES[config.status])
        and (config.location == nil or (type(config.location) == 'string' and #config.location <= 2048))), 'WAF_RULE_ACTION_INVALID')
    assert(type(rule.matcher_groups) == 'table' and #rule.matcher_groups >= 1 and #rule.matcher_groups <= 10, 'WAF_RULE_GROUPS_INVALID')
    for _, group in ipairs(rule.matcher_groups) do
        assert(type(group) == 'table' and type(group.matcher) == 'table' and #group.matcher >= 1 and #group.matcher <= 10,
            'WAF_RULE_GROUPS_INVALID')
        for _, c in ipairs(group.matcher) do
            assert(type(c) == 'table' and FIELDS[c.field] and OPS[c.op], 'WAF_CONDITION_INVALID')
            assert((FIELDS[c.field] == 'key') == (c.key ~= nil) and (c.key == nil or type(c.key) == 'string'), 'WAF_CONDITION_KEY_INVALID')
            assert(c.value == nil or (type(c.value) == 'table' and #c.value <= 1000), 'WAF_CONDITION_VALUE_INVALID')
            for _, v in ipairs(c.value or {}) do assert(type(v) == 'string', 'WAF_CONDITION_VALUE_INVALID') end
            if c.op ~= 'exists' and c.op ~= 'not_exists' then assert(c.value and #c.value >= 1, 'WAF_CONDITION_VALUE_INVALID') end
            if c.transform ~= nil then
                assert(type(c.transform) == 'table' and #c.transform <= 3, 'WAF_CONDITION_TRANSFORM_INVALID')
                for _, t in ipairs(c.transform) do assert(TRANSFORMS[t], 'WAF_CONDITION_TRANSFORM_INVALID') end
            end
        end
    end
end

-- validate_rules checks a rule list (a site's allow rules, or a library's).
function M.validate_rules(rules)
    assert(type(rules) == 'table' and #rules <= M.MAX_RULES, 'WAF_RULES_INVALID')
    for _, rule in ipairs(rules) do M.validate_rule(rule) end
end

-- index_libraries turns the bundle's list of libraries, `[{id, name, rules}, …]`, into the table by id
-- the node works with. A table that is already by id is returned as it is.
function M.index_libraries(libraries)
    assert(type(libraries) == 'table', 'WAF_LIBRARIES_INVALID')
    if next(libraries) == nil or libraries[1] == nil then return libraries end
    local out = {}
    for _, library in ipairs(libraries) do
        assert(type(library) == 'table' and type(library.id) == 'string' and out[library.id] == nil, 'WAF_LIBRARIES_INVALID')
        out[library.id] = { name = library.name, rules = library.rules }
    end
    return out
end

-- validate_libraries checks the policy's `waf_libraries`: libraries by id.
function M.validate_libraries(libraries)
    assert(type(libraries) == 'table', 'WAF_LIBRARIES_INVALID')
    for id, library in pairs(libraries) do
        assert(type(id) == 'string' and id:match('^[1-9]%d*$') and type(library) == 'table' and type(library.name) == 'string'
            and #library.name <= 64, 'WAF_LIBRARIES_INVALID')
        M.validate_rules(library.rules)
    end
end

-- validate_site checks the references and the auto-ban setting of a site's `waf` section.
function M.validate_site(waf, libraries)
    if waf.libraries ~= nil then
        assert(type(waf.libraries) == 'table' and #waf.libraries <= 50, 'WAF_SITE_LIBRARIES_INVALID')
        for _, id in ipairs(waf.libraries) do
            assert(type(id) == 'string' and id:match('^[1-9]%d*$') and (libraries == nil or libraries[id]), 'WAF_SITE_LIBRARIES_INVALID')
        end
    end
    if waf.allow ~= nil then
        M.validate_rules(waf.allow)
        assert(#waf.allow <= 100, 'WAF_ALLOW_INVALID')
        for _, rule in ipairs(waf.allow) do assert(rule.action == 'pass', 'WAF_ALLOW_INVALID') end
    end
    local ban = waf.auto_ban
    if ban ~= nil then
        local function integer(v, low, high) return type(v) == 'number' and v % 1 == 0 and v >= low and v <= high end
        assert(type(ban) == 'table' and type(ban.enabled) == 'boolean' and integer(ban.window_seconds, 10, 3600)
            and integer(ban.threshold, 1, 100000) and integer(ban.ban_seconds, 10, 86400), 'WAF_AUTO_BAN_INVALID')
    end
end

-- ---- request facts ----
-- `facts` is a table of the request: host, scheme, method, uri, path, ip, country, province, city,
-- isp, asn, tls_fingerprint, and `headers` (lower-case name → list), `args`, `cookies` (name → list),
-- `body` (text). `headers`, `args`, `cookies` and `body` may also be functions, called at most once,
-- so a request that no rule asks about does not pay for reading them.

local function lazy(facts, name)
    local value = facts[name]
    if type(value) == 'function' then
        value = value()
        facts[name] = value == nil and false or value
    end
    return value or nil
end

local function single(value)
    if value == nil or value == '' then return nil end
    return { value }
end

local function nonempty(list)
    if type(list) == 'string' then list = { list } end
    if not list then return nil end
    local out
    for _, v in ipairs(list) do
        if v ~= '' then
            out = out or {}
            out[#out + 1] = v
        end
    end
    return out
end

local function clock(now, format)
    return os.date('!' .. format, math.floor(now))
end

-- candidates lists the values of the field a condition reads (nil when it has none).
local function candidates(c, facts, now)
    local field = c.field
    if field == 'host' then return single(facts.host and facts.host:lower())
    elseif field == 'method' then return single(facts.method and facts.method:upper())
    elseif field == 'country' then return single(facts.country and facts.country:upper())
    elseif field == 'header' then
        local headers = lazy(facts, 'headers')
        return headers and nonempty(headers[c.key:lower()])
    elseif field == 'arg' then
        local args = lazy(facts, 'args')
        return args and nonempty(args[c.key])
    elseif field == 'cookie' then
        local cookies = lazy(facts, 'cookies')
        return cookies and nonempty(cookies[c.key])
    elseif field == 'body' then return single(lazy(facts, 'body'))
    elseif field == 'date' then return { clock(now, '%Y-%m-%d') }
    elseif field == 'time' then return { clock(now, '%H:%M:%S') }
    elseif field == 'weekday' then
        local day = tonumber(clock(now, '%w'))
        return { tostring(day == 0 and 7 or day) }
    end
    return single(facts[field])
end

-- ---- conditions ----

local function url_decode(value)
    local text = value:gsub('+', ' ')
    -- A malformed escape leaves the whole value as it was (the Go reference does the same).
    if text:find('%%%X') or text:find('%%%x%X') or text:find('%%%x?$') then return value end
    return (text:gsub('%%(%x%x)', function(hex) return string.char(tonumber(hex, 16)) end))
end

local function transform(value, steps)
    for _, step in ipairs(steps) do
        if step == 'lower' then value = value:lower()
        elseif step == 'url_decode' then value = url_decode(value)
        elseif step == 'length' then value = tostring(#value) end
    end
    return value
end

local function number(text)
    if text:find('^[+-]?%d+$') or text:find('^[+-]?%d+%.%d+$') then return tonumber(text) end
    return nil
end

local function default_regex(subject, pattern)
    return ngx.re.find(subject, pattern, 'jo') ~= nil
end

local function same_ip(got, want)
    local a, b = matcher.parse_ip(got), matcher.parse_ip(want)
    return a ~= nil and a == b
end

local function holds(c, got, regex)
    local op, field = c.op, c.field
    for _, want in ipairs(c.value) do
        local ok = false
        if op == 'eq' or op == 'ne' or op == 'in' then
            if field == 'ip' then ok = same_ip(got, want) else ok = got == want end
        elseif op == 'contains' or op == 'not_contains' then ok = got:find(want, 1, true) ~= nil
        elseif op == 'prefix' then ok = got:sub(1, #want) == want
        elseif op == 'suffix' then ok = want == '' or got:sub(-#want) == want
        elseif op == 'regex' or op == 'not_regex' then ok = regex(got, want) and true or false
        elseif op == 'gt' or op == 'lt' then
            if field == 'date' or field == 'time' then
                ok = (op == 'gt' and got > want) or (op == 'lt' and got < want)
            else
                local a, b = number(got), number(want)
                ok = a ~= nil and b ~= nil and ((op == 'gt' and a > b) or (op == 'lt' and a < b))
            end
        elseif op == 'in_cidr' then
            local address = matcher.parse_ip(got)
            local base, bits = matcher.cidr(want)
            ok = address ~= nil and base ~= nil and matcher.in_prefix(address, base, bits)
        end
        if ok then return true end
    end
    return false
end

local function condition_holds(c, facts, now, regex)
    local values = candidates(c, facts, now)
    if c.op == 'exists' then return values ~= nil end
    if c.op == 'not_exists' then return values == nil end
    local any = false
    if values then
        local steps = c.transform
        for _, v in ipairs(values) do
            if steps and #steps > 0 then v = transform(v, steps) end
            if holds(c, v, regex) then
                any = true
                break
            end
        end
    end
    if NEGATED[c.op] then return not any end
    return any
end

-- rule_matches reports whether any group holds, a group when all its conditions do.
function M.rule_matches(rule, facts, now, regex)
    regex = regex or default_regex
    for _, group in ipairs(rule.matcher_groups) do
        local all = true
        for _, c in ipairs(group.matcher) do
            if not condition_holds(c, facts, now, regex) then
                all = false
                break
            end
        end
        if all then return true end
    end
    return false
end

-- ---- evaluation ----

local function enabled(rule) return rule.enable ~= false end

local function event(library, id, rule, action)
    return {
        module = library, library_id = id, attack = 'rule', kind = 'library', location = rule.id,
        snippet = rule.name, action = action, rule = rule.id,
    }
end

-- evaluate runs the site's allow rules, then its libraries. It returns
--   {verdict = 'pass'|'block'|'none', events = {...}, response = {status, location}}
-- `pass` ends all WAF checking (the built-in modules are skipped); `block` carries the answer of the
-- rule; `none` means go on with the built-in modules. `observe` hits are in `events` only and never
-- change the verdict, nor do they count towards the automatic ban. / R-WAF-01, R-WAF-03
function M.evaluate(waf, libraries, facts, now, regex)
    regex = regex or default_regex
    local out = { verdict = 'none', events = {} }
    for _, rule in ipairs(waf.allow or {}) do
        if enabled(rule) and M.rule_matches(rule, facts, now, regex) then
            out.verdict = 'pass'
            out.rule = rule.id
            return out
        end
    end
    for _, id in ipairs(waf.libraries or {}) do
        local library = libraries and libraries[id]
        if library then
            for _, rule in ipairs(library.rules) do
                if enabled(rule) and M.rule_matches(rule, facts, now, regex) then
                    if rule.action == 'pass' then
                        out.verdict = 'pass'
                        out.rule = rule.id
                        return out
                    elseif rule.action == 'observe' then
                        out.events[#out.events + 1] = event(library.name, id, rule, 'observe')
                    else
                        local config = rule.action_config or {}
                        out.events[#out.events + 1] = event(library.name, id, rule, 'block')
                        out.verdict = 'block'
                        out.rule = rule.id
                        out.response = { status = config.status or 403, location = config.location }
                        return out
                    end
                end
            end
        end
    end
    return out
end

return M
