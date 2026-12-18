-- M7-08 / §9.14, §10.8: the built-in WAF modules applied to one request. The engine is pure: the
-- request is described by a plain table and the libinjection adapter and the JSON decoder are passed
-- in, so busted runs it without Nginx. It collects the values a request carries (path, query,
-- cookies, headers, body), counts them against the limits and lets every module that is switched
-- on look at each value after the decoding steps that module asked for. / R-WAF-01, R-WAF-04
local decode = require('cdn.waf.decode')
local limits_mod = require('cdn.waf.limits')

local find, lower, sub, gmatch = string.find, string.lower, string.sub, string.gmatch

local M = {}

-- The ten built-in modules, in the order they are run. Their ids are the keys of `site.waf.modules`.
M.MODULES = {
    require('cdn.waf.modules.sqli'),
    require('cdn.waf.modules.xss'),
    require('cdn.waf.modules.file_upload'),
    require('cdn.waf.modules.file_include'),
    require('cdn.waf.modules.cmd_injection'),
    require('cdn.waf.modules.java_code'),
    require('cdn.waf.modules.java_deserialization'),
    require('cdn.waf.modules.php_code'),
    require('cdn.waf.modules.php_deserialization'),
    require('cdn.waf.modules.ssti'),
}
M.BY_ID = {}
for _, module in ipairs(M.MODULES) do
    M.BY_ID[module.id] = module
    module.steps_list = decode.normalize(module.steps)
end

M.MODES = { disabled = true, observe = true, protect = true }
M.SNIPPET_BYTES = 256

-- validate checks the `waf` section of a site policy.
function M.validate(waf)
    assert(type(waf) == 'table' and type(waf.enabled) == 'boolean', 'WAF_INVALID')
    for name in pairs(waf) do
        assert(name == 'enabled' or name == 'modules' or name == 'libraries' or name == 'allow' or name == 'auto_ban', 'WAF_FIELD_UNKNOWN')
    end
    if waf.modules ~= nil then
        assert(type(waf.modules) == 'table', 'WAF_MODULES_INVALID')
        for id, mode in pairs(waf.modules) do
            assert(M.BY_ID[id], 'WAF_MODULE_UNKNOWN')
            assert(M.MODES[mode], 'WAF_MODE_INVALID')
        end
    end
end

-- validate_global checks `firewall.waf`: the master switch and the limits of one request.
function M.validate_global(section)
    assert(type(section) == 'table' and type(section.enabled) == 'boolean', 'FIREWALL_WAF_INVALID')
    for name in pairs(section) do assert(name == 'enabled' or name == 'limits', 'FIREWALL_WAF_FIELD_UNKNOWN') end
    limits_mod.resolve(section.limits)
end

local resolved = setmetatable({}, { __mode = 'k' })

-- settings returns what is switched on for a site: every module whose mode is not `disabled`,
-- with its mode. Modules the site does not mention are in `protect`, the default of the specification.
function M.settings(waf)
    local cached = resolved[waf]
    if cached then return cached end
    local active = {}
    for _, module in ipairs(M.MODULES) do
        local mode = waf.modules and waf.modules[module.id] or 'protect'
        if mode ~= 'disabled' then active[#active + 1] = { module = module, id = module.id, mode = mode } end
    end
    cached = { enabled = waf.enabled, active = active }
    resolved[waf] = cached
    return cached
end

local global_limits = setmetatable({}, { __mode = 'k' })

-- limits returns the resolved limits of `firewall.waf` (or the recommended ones).
function M.limits(section)
    if not section then return limits_mod.resolve(nil) end
    local cached = global_limits[section]
    if not cached then
        cached = limits_mod.resolve(section.limits)
        global_limits[section] = cached
    end
    return cached
end

-- needs_detector tells whether a site's modules need libinjection to be loaded.
function M.needs_detector(waf)
    if not waf or not waf.enabled then return false end
    for _, entry in ipairs(M.settings(waf).active) do
        if entry.module.needs_detector then return true end
    end
    return false
end

-- snippet cuts a hit to what the log keeps (256 bytes), never inside a UTF-8 sequence.
function M.snippet(text)
    if #text <= M.SNIPPET_BYTES then return text end
    local cut = sub(text, 1, M.SNIPPET_BYTES)
    local i = #cut
    while i > 0 and cut:byte(i) >= 128 and cut:byte(i) < 192 do i = i - 1 end
    if i > 0 and cut:byte(i) >= 192 then
        local lead = cut:byte(i)
        local need = lead >= 240 and 4 or lead >= 224 and 3 or 2
        if #cut - i + 1 < need then cut = sub(cut, 1, i - 1) end
    end
    return cut
end

local function capped(text, size) return #text > size and sub(text, 1, size) or text end

local State = {}
State.__index = State

-- fail ends the inspection: the request went over a limit.
function State:over(name)
    self.stop = true
    self.events[#self.events + 1] = {
        module = 'limits', attack = 'limit_exceeded', location = 'request', snippet = name, action = 'block',
        reason = name, kind = 'limit',
    }
    self.blocked = true
    return false
end

-- scan runs the modules on one value. `free` leaves its size out of the scanned bytes, for values
-- cut out of a body that was counted whole.
function State:scan(kind, name, value, location, free)
    if self.stop or value == '' then return not self.stop end
    local tracker = self.tracker
    -- The limit on one parameter counts the values that share a name; a name has no name of its own.
    if not tracker:item(name and (kind .. ':' .. name) or nil, free and 0 or #value) then
        return self:over(tracker.exceeded)
    end
    local item = { kind = kind, name = name, location = location, value = value }
    local decoder = decode.new(value)
    for _, entry in ipairs(self.active) do
        local module = entry.module
        if module.kinds[kind] and not self.done[entry.id] then
            if not tracker:detect() then return self:over(tracker.exceeded) end
            local hit, err
            if module.needs_detector and not self.ctx.detector then
                -- Never "clean": a node without the library must not look as if it had checked.
                err = 'libinjection unavailable'
            else
                hit, err = module.check(decoder:view(module.steps_list), item, self.ctx)
            end
            local failed = hit == nil and err ~= nil
            if hit or failed then
                -- A library error is not "clean": the value is judged like a hit.
                self.done[entry.id] = true
                local protect = entry.mode == 'protect'
                self.events[#self.events + 1] = {
                    module = entry.id, attack = failed and 'detector_error' or module.attack, kind = kind,
                    location = location, snippet = M.snippet(failed and tostring(err) or hit),
                    action = protect and 'block' or 'observe',
                }
                if protect then
                    self.blocked, self.stop = true, true
                    return false
                end
            end
        end
    end
    return true
end

-- Header names that are not inspected: the size, the connection, secrets, caching and browser hints.
local SKIP_HEADERS = {
    ['content-length'] = true, connection = true, authorization = true, ['proxy-authorization'] = true,
    cookie = true, ['if-none-match'] = true, ['if-modified-since'] = true, ['if-range'] = true, range = true,
    ['upgrade-insecure-requests'] = true, ['accept-encoding'] = true, te = true, ['keep-alive'] = true,
}

local function name_of(raw)
    return capped(lower(decode.url(raw)), 64)
end

-- pairs_of walks a query string or an urlencoded body: names and values, undecoded.
function State:pairs_of(text, name_kind, value_kind, prefix, is_field)
    for piece in gmatch(text, '[^&]+') do
        if self.stop then return end
        if is_field and not self.tracker:field() then return self:over(self.tracker.exceeded) end
        local key, value = piece:match('^([^=]*)=?(.*)$')
        local name = name_of(key)
        local free = is_field
        if key ~= '' and not self:scan(name_kind, nil, key, prefix .. ':' .. name, free) then return end
        if value ~= '' and not self:scan(value_kind, name, value, prefix .. ':' .. name, free) then return end
    end
end

function State:headers(headers)
    local names = {}
    for name in pairs(headers) do names[#names + 1] = name end
    table.sort(names)
    for _, name in ipairs(names) do
        local key = lower(name)
        if not SKIP_HEADERS[key] and sub(key, 1, 4) ~= 'sec-' then
            local value = headers[name]
            local list = type(value) == 'table' and value or { value }
            for _, entry in ipairs(list) do
                if type(entry) == 'string' and not self:scan('header', key, capped(entry, 8192), 'header:' .. key) then
                    return
                end
            end
        end
    end
end

function State:cookies(raw)
    for piece in gmatch(raw, '[^;]+') do
        local name, value = piece:match('^%s*([^=%s]*)%s*=?%s*(.*)$')
        if name and value ~= '' and not self:scan('cookie', lower(name), value, 'cookie:' .. capped(name, 64)) then
            return
        end
    end
end

-- json walks a decoded JSON body. A key and a string value are inspected; every key, value and
-- structure is counted against the limits of §9.14.
function State:json(node, path, depth, name)
    local limits = self.limits
    self.json_total = self.json_total + 1
    if self.json_total > limits.json_total then return self:over('json_total') end
    local kind = type(node)
    if kind == 'table' then
        if depth > limits.json_depth then return self:over('json_depth') end
        if node[1] ~= nil then
            for index, value in ipairs(node) do
                if not self:json(value, capped(path, 120) .. '[' .. index .. ']', depth + 1, name) then return false end
            end
            return true
        end
        for key, value in pairs(node) do
            local text = tostring(key)
            self.json_fields = self.json_fields + 1
            if self.json_fields > limits.json_fields then return self:over('json_fields') end
            if #text > limits.json_item_bytes then return self:over('json_item_bytes') end
            local child = capped(path, 120) .. '.' .. capped(text, 60)
            if not self:scan('json_key', nil, text, 'json:' .. child, true) then return false end
            if not self:json(value, child, depth + 1, lower(capped(text, 64))) then return false end
        end
        return true
    end
    self.json_fields = self.json_fields + 1
    if self.json_fields > limits.json_fields then return self:over('json_fields') end
    if kind == 'string' then
        if #node > limits.json_item_bytes then return self:over('json_item_bytes') end
        return self:scan('json_value', name, node, 'json:' .. path, true)
    end
    return true
end

-- multipart walks the parts of a multipart body: field names and values, file names and the first
-- bytes of every file. The rest of a file is not read, which is what makes an upload cheap.
local FILE_HEAD = 4096

function State:multipart(body, boundary)
    local delimiter = '--' .. boundary
    local position = find(body, delimiter, 1, true)
    if not position then return false end
    while not self.stop do
        position = position + #delimiter
        if sub(body, position, position + 1) == '--' then return true end
        local head_start = position + (sub(body, position, position + 1) == '\r\n' and 2 or 1)
        local head_end = find(body, '\r\n\r\n', head_start - 2, true)
        local gap = 4
        if not head_end then
            head_end = find(body, '\n\n', head_start - 1, true)
            gap = 2
        end
        if not head_end then return true end
        local headers = sub(body, head_start, head_end - 1)
        local content_start = head_end + gap
        local next_delimiter = find(body, '\r\n' .. delimiter, content_start - 2, true)
            or find(body, '\n' .. delimiter, content_start - 1, true)
        local content_end = next_delimiter and next_delimiter - 1 or #body
        local is_file = headers:find('[%s;]filename=') ~= nil
        -- Only the head of a file is copied out of the body; its other bytes are never read.
        local last = is_file and math.min(content_end, content_start + FILE_HEAD - 1) or content_end
        local content = content_end >= content_start and sub(body, content_start, last) or ''
        if not self.tracker:field() then return self:over(self.tracker.exceeded) end
        local field = headers:match('[%s;]name="([^"]*)"') or headers:match('[%s;]name=([^%s;]+)') or ''
        local filename = headers:match('[%s;]filename="([^"]*)"') or headers:match('[%s;]filename=([^%s;]+)')
        local label = capped(field, 64)
        if field ~= '' and not self:scan('form_name', nil, field, 'form:' .. label, true) then return true end
        if filename then
            if filename ~= '' and not self:scan('filename', lower(label), filename, 'file:' .. label, true) then
                return true
            end
            if content ~= '' and not self:scan('file_head', lower(label), content, 'file:' .. label, true) then
                return true
            end
        elseif not self:scan('form', lower(label), content, 'form:' .. label, true) then
            return true
        end
        if not next_delimiter then return true end
        position = next_delimiter + (sub(body, next_delimiter, next_delimiter) == '\r' and 2 or 1)
    end
    return true
end

local TEXT_TYPES = { ['application/xml'] = true, ['application/javascript'] = true, ['application/graphql'] = true,
    ['application/soap+xml'] = true, ['application/x-javascript'] = true, ['application/ld+json'] = true }

-- Bodies that carry bytes, not text: only their first bytes are read, for the modules that know
-- serialization formats (Java and PHP).
local BINARY_TYPES = { ['application/octet-stream'] = true, ['application/x-java-serialized-object'] = true,
    ['application/x-java-object'] = true, ['application/x-serialized'] = true, ['application/x-php-serialized'] = true }
local BINARY_HEAD = 8192

local function body_class(content_type)
    local main = lower(content_type or ''):match('^%s*([^;%s]*)') or ''
    if main == '' then return 'text' end
    if BINARY_TYPES[main] then return 'binary' end
    if main == 'application/xml' or main == 'text/xml' or main == 'application/soap+xml' or sub(main, -4) == '+xml' then
        return 'xml'
    end
    if main == 'application/x-www-form-urlencoded' then return 'form' end
    if main == 'multipart/form-data' then return 'multipart' end
    if main == 'application/json' or main == 'text/json' or sub(main, -5) == '+json' then return 'json' end
    if sub(main, 1, 5) == 'text/' or TEXT_TYPES[main] then return 'text' end
    return 'skip'
end

function State:body(request)
    if not request.body then return end
    local class = body_class(request.content_type)
    if class == 'skip' then return end
    local length = request.content_length
    if length == 0 then return end
    local limits = self.limits
    if class == 'binary' then
        -- A binary body is read only when it is small enough to hold in memory; a large upload passes unread.
        if length and length > limits.scan_bytes then return end
        local head = request.body(limits.scan_bytes)
        if head == nil or head == '' then return end
        if not self.tracker:scan(math.min(#head, BINARY_HEAD)) then return self:over(self.tracker.exceeded) end
        self:scan('binary_head', nil, sub(head, 1, BINARY_HEAD), 'body', true)
        return
    end
    local cap = class == 'json' and limits.json_body_bytes or limits.scan_bytes
    if length and length > cap then return self:over(class == 'json' and 'json_body_bytes' or 'scan_bytes') end
    local body, size = request.body(cap)
    if body == nil then
        if size and size > cap then return self:over(class == 'json' and 'json_body_bytes' or 'scan_bytes') end
        return
    end
    if body == '' then return end
    if not self.tracker:scan(#body) then return self:over(self.tracker.exceeded) end
    if class == 'form' then return self:pairs_of(body, 'form_name', 'form', 'form', true) end
    if class == 'multipart' then
        local boundary = request.content_type:match('[Bb]oundary="?([^";%s]+)"?')
        if boundary and #boundary <= 200 and self:multipart(body, boundary) then return end
        -- No usable boundary: the body is read as the text it is.
    end
    if class == 'json' then
        local value, err = self.deps.json_decode(body)
        if value ~= nil and type(value) == 'table' then
            self.json_total, self.json_fields = 0, 0
            self:json(value, '', 1, nil)
            return
        end
        if err and tostring(err):find('nested', 1, true) then return self:over('json_depth') end
        -- Not valid JSON (or a bare scalar): it is read as text, which is what an attacker hopes it is not.
    end
    self:scan(class == 'xml' and 'xml_body' or 'body', nil, body, 'body', true)
end

-- inspect applies the modules to a request. `request` fields:
--   path, query, headers (name -> value or list), method, content_type, content_length (nil if unknown),
--   body(cap) -> text, or nil and the size when it is larger than `cap`.
-- `deps`: detector (the libinjection adapter), json_decode(text) -> value or nil, error.
-- Returns { action = 'pass' | 'observe' | 'block', events = {...} }; every event has module, attack,
-- kind, location, snippet and action ('observe' or 'block'). / R-WAF-01, R-WAF-04
function M.inspect(settings, limits, request, deps)
    local state = setmetatable({
        active = settings.active, limits = limits, tracker = limits_mod.new(limits), events = {}, done = {},
        ctx = { detector = deps.detector }, deps = deps, json_total = 0, json_fields = 0,
    }, State)
    if request.path then state:scan('path', nil, request.path, 'path') end
    if request.query and not state.stop then state:pairs_of(request.query, 'arg_name', 'arg', 'arg', false) end
    local headers = request.headers or {}
    if headers.cookie and not state.stop then
        local cookie = type(headers.cookie) == 'table' and table.concat(headers.cookie, ';') or headers.cookie
        state:cookies(cookie)
    end
    if not state.stop then state:headers(headers) end
    if not state.stop then state:body(request) end
    local action = 'pass'
    if state.blocked then
        action = 'block'
    elseif #state.events > 0 then
        action = 'observe'
    end
    return {
        action = action, events = state.events, items = state.tracker.items, detections = state.tracker.detections,
    }
end

return M
