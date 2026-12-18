-- M7-08 / §9.14 模板注入（SSTI）: the delimiters of the template engines (`{{ }}`, `{% %}`, `${ }`,
-- `#{ }`, `*{ }`, `<% %>`, `<# >`) with something inside that no ordinary input has: the internals
-- of the language (`__class__`), a call to the system, or the arithmetic probe (`{{7*7}}`) an attacker
-- sends to find out which engine renders the page.
local common = require('cdn.waf.common')

local find = string.find

local TOKENS = { '__class__', '__mro__', '__subclasses__', '__globals__', '__builtins__', '__import__', '__init__',
    '__base__', '__dict__', '.popen(', 'os.system', 'os.popen', 'subprocess', 'lipsum', 'cycler', 'joiner',
    'namespace(', '_self.env', 'registerundefinedfiltercallback', 'getfilter(', '|attr(', 't(java', 'new java.',
    'getclass(', 'getruntime', 'processbuilder', 'forname(', 'freemarker.template.utility', '?new(', '.exec(',
    'eval(', 'system(', 'passthru(', 'shell_exec(', 'popen(', 'phpinfo(', 'process.mainmodule', 'child_process',
    'import os', 'require(', 'runtime.exec', 'request.application', 'config.items', 'self._templatereference' }

local PAIRS = {
    { '{{', '}}' }, { '{%', '%}' }, { '${', '}' }, { '#{', '}' }, { '*{', '}' }, { '@{', '}' },
    { '<%', '%>' }, { '<#', '>' }, { '{php}', '{/php}' },
}

-- probe is true for an arithmetic expression of literals, the way `7*7` is written.
local function probe(inner)
    local text = inner:gsub('^%s+', ''):gsub('^[=%-#]%s*', ''):gsub('%s+$', '')
    if text:find('^%(?%d+%)?%s*[%*%+%-/]%s*%(?%d+%)?$') then return true end
    if text:find('^%d+%s*%*%s*[\'"]%d+[\'"]$') then return true end
    if text:find('^[\'"]%d+[\'"]%s*%*%s*%d+$') then return true end
    return false
end

return {
    id = 'ssti',
    attack = 'template_injection',
    steps = { 'url', 'html', 'escapes', 'nul', 'whitespace', 'lower' },
    kinds = common.kinds(common.WIDE, common.NAMES),
    check = function(view)
        if find(view, '{php}', 1, true) then return common.around(view, find(view, '{php}', 1, true)) end
        if find(view, '#set', 1, true) then
            -- Velocity: `#set($x = $class.inspect(...))`.
            local at = find(view, '#set%s*%(')
            if at then
                local token = common.first(view:sub(at, at + 300), { 'runtime', 'processbuilder', 'getclass', 'forname', 'classloader', 'exec(' })
                if token then return common.around(view, at) end
            end
        end
        for _, pair in ipairs(PAIRS) do
            local open, close = pair[1], pair[2]
            local from, rounds = 1, 0
            while rounds < 32 do
                local start = find(view, open, from, true)
                if not start then break end
                rounds = rounds + 1
                local finish = find(view, close, start + #open, true)
                local inner = view:sub(start + #open, (finish or (start + #open + 400)) - 1)
                if #inner > 2048 then inner = inner:sub(1, 2048) end
                if probe(inner) or common.first(inner, TOKENS) or (open == '<%' and find(inner, '`', 1, true)) then return common.around(view, start, 96) end
                from = start + #open
            end
        end
        local at = find(view, '@%(%s*%d+%s*%*%s*%d+%s*%)')
        if at then return common.around(view, at) end
        return nil
    end,
}
