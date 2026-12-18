-- M7-08 / §9.14 文件上传: an uploaded file that a server would run. Two things are judged: the file
-- name (an executable extension, also hidden behind a second extension, a trailing dot or a NUL)
-- and the first bytes of the content (script markers inside a file that claims to be a picture).
local common = require('cdn.waf.common')

local find = string.find

-- Extensions of files a web server or the system executes.
local EXECUTABLE = {}
for name in ([[php php2 php3 php4 php5 php6 php7 php8 phtml pht phps phar phpt inc
    jsp jspx jspa jsw jsv jspf asp aspx asa asax ascx ashx asmx cer cdx cshtml vbhtml
    cgi pl py rb sh bash exe dll bat cmd com scr msi jar war ear htaccess htpasswd
    shtml shtm stm]]):gmatch('%S+') do
    EXECUTABLE[name] = true
end

-- Files that change how the server behaves, whatever their extension means elsewhere.
local SPECIAL = { ['.user.ini'] = true, ['php.ini'] = true, ['web.config'] = true, ['.htaccess'] = true,
    ['.htpasswd'] = true }

-- Content that starts a program inside what is meant to be data. Searched in the first bytes.
local MARKERS = { '<?php', '<?=', '<%@', '<jsp:', '<script runat', '<%eval', '<% eval', '<%execute', '<%response.', '<%runtime',
    '<%=runtime', '<%=process', '__halt_compiler' }

return {
    id = 'file_upload',
    attack = 'file_upload',
    steps = { 'url', 'html', 'escapes', 'nul', 'whitespace', 'lower' },
    kinds = common.kinds({ 'filename', 'file_head' }),
    check = function(view, item)
        if item.kind == 'file_head' then
            local marker, at = common.first(view, MARKERS)
            if marker then return common.around(view, at, 48) end
            local start = find(view, '#!/', 1, true)
            if start == 1 then return common.around(view, 1, 48) end
            return nil
        end
        -- The name: every part between dots after the first is an extension a server may pick.
        local name = view:gsub('[\\/]+', '/'):match('([^/]*)$') or view
        name = name:gsub('[%s%.]+$', ''):gsub('::%$data$', '')
        if name == '' then return nil end
        if SPECIAL[name] then return name end
        local first = true
        for part in name:gmatch('[^%.]+') do
            if first then
                first = false
                -- `.htaccess` and `.user.ini` have no name before the dot.
                if name:sub(1, 1) == '.' and EXECUTABLE[part] then return name end
            elseif EXECUTABLE[part] then
                return name
            end
        end
        return nil
    end,
}
