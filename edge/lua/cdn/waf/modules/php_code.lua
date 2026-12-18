-- M7-08 / §9.14 PHP 代码注入: PHP source in a request, or a call that runs a string as code or as a
-- command with an argument that comes from the request or is hidden by an encoder.
local common = require('cdn.waf.common')

local find = string.find

-- Calls that execute what they are given. `quoted` ones are suspect with a literal argument too.
local QUOTED = { eval = true, assert = true, create_function = true, system = true, passthru = true,
    shell_exec = true, exec = true, popen = true, proc_open = true, pcntl_exec = true }
local DYNAMIC = { call_user_func = true, call_user_func_array = true, array_map = true, usort = true,
    uasort = true, uksort = true, preg_replace_callback = true, register_shutdown_function = true,
    register_tick_function = true, ob_start = true, file_put_contents = true }
-- What an argument starts with when it comes from the request or is decoded on the fly.
local WRAPPED = { 'base64_decode', 'gzinflate', 'gzuncompress', 'gzdecode', 'str_rot13', 'hex2bin', 'chr', 'pack',
    'file_get_contents', 'stripslashes', 'urldecode', 'rawurldecode', 'strrev', 'convert_uudecode' }
local WRAPPED_SET = {}
for _, name in ipairs(WRAPPED) do WRAPPED_SET[name] = true end

local function argument_is_dynamic(text, position)
    local rest = text:sub(position, position + 80):gsub('^%s+', '')
    local first = rest:sub(1, 1)
    if first == '$' then return true end
    local name = rest:match('^([%w_]+)%s*%(')
    return name ~= nil and WRAPPED_SET[name] == true
end

local function argument_is_quoted(text, position)
    local first = text:sub(position, position + 8):match('^%s*(.)')
    return first == "'" or first == '"' or first == '$'
end

return {
    id = 'php_code',
    attack = 'php_code_injection',
    steps = { 'url', 'html', 'escapes', 'nul', 'whitespace', 'lower' },
    kinds = common.kinds(common.WIDE),
    check = function(view)
        local at = find(view, '<?php', 1, true) or find(view, '<?=', 1, true)
        if at then return common.around(view, at) end
        if find(view, 'auto_prepend_file', 1, true) or find(view, 'allow_url_include', 1, true) then
            return common.around(view, find(view, 'auto_prepend_file', 1, true) or find(view, 'allow_url_include', 1, true))
        end
        if not find(view, '(', 1, true) then return nil end
        local from = 1
        while true do
            local start, finish, name = find(view, '([%a_][%w_]*)%s*%(', from)
            if not start then return nil end
            from = finish + 1
            local previous = view:sub(start - 1, start - 1)
            if previous ~= '>' and previous ~= ':' and previous ~= '.' then
                if QUOTED[name] and (argument_is_dynamic(view, finish + 1) or argument_is_quoted(view, finish + 1)) then
                    return common.around(view, start)
                end
                if DYNAMIC[name] and argument_is_dynamic(view, finish + 1) then
                    return common.around(view, start)
                end
                if name == 'preg_replace'
                    and view:sub(finish + 1, finish + 120):find('/[imsxuadj]*e[imsxuadj]*[\'"]%s*,') then
                    return common.around(view, start)
                end
            end
        end
    end,
}
