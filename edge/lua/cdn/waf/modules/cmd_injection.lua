-- M7-08 / §9.14 命令注入: a shell separator followed by a command, a command substitution, or the
-- well-known pieces of a reverse shell. A separator or a command word alone is not an attack: the
-- word after the separator must be a command, and a command that is also an ordinary English
-- word (`cat`, `type`) must also be followed by something that looks like an argument.
local common = require('cdn.waf.common')

local find = string.find

-- Commands that are rarely anything else after a separator.
local STRONG = {}
for word in ([[cat ls id whoami uname pwd ifconfig ipconfig netstat wget curl nc ncat netcat bash sh zsh ksh csh dash
    python python2 python3 perl ruby php powershell pwsh cmd certutil bitsadmin ping nslookup chmod chown rm busybox
    tftp telnet ssh scp base64 printenv crontab useradd passwd sudo nmap tasklist taskkill systeminfo wmic sleep
    mkfifo rmdir mkdir touch chgrp lsof]]):gmatch('%S+') do
    STRONG[word] = true
end
-- Commands that are ordinary words too: only with an option, a path or a variable after them.
local WEAK = {}
for word in ([[echo env set type find more head tail copy del dig su ps tar grep awk sed kill export mv cp ftp net
    reg hostname dir node lua nc.exe date time ver vol whois xargs tee open start call exec eval]]):gmatch('%S+') do
    WEAK[word] = true
end
local FIXED = { '/bin/sh', '/bin/bash', '/bin/dash', '/bin/zsh', '/bin/ksh', '/usr/bin/env ', '/dev/tcp/', '/dev/udp/',
    'cmd.exe', 'cmd /c', 'cmd /k', 'powershell -', 'powershell.exe', 'pwsh -', '${ifs}', '$ifs$', 'bash -i', 'mkfifo ' }

-- Characters that start a new command.
local SEPARATORS = '[;|&\n\r`]'

-- Commands whose argument is a host or a URL: a dotted name after them is an argument.
local HOSTY = { curl = true, wget = true, nslookup = true, ping = true, nc = true, ncat = true, netcat = true,
    ssh = true, telnet = true, scp = true, ftp = true, tftp = true, dig = true, whois = true, nmap = true }

local function argument_like(tail, word)
    -- After the command word: nothing, a shell character, or a blank and then something that is not prose.
    if tail == '' then return true end
    local first = tail:sub(1, 1)
    if find(first, '[;|&<>`)$%(\n\r]') then return true end
    if first ~= ' ' then return false end
    local arg = tail:match('^%s*(.)')
    if arg == nil or find(arg, '[%-/%.$\'"`~%%%d@\\]') ~= nil then return true end
    return HOSTY[word] == true and find(tail:match('^%s*(%S+)'), '[%.:]') ~= nil
end

local function weak_argument(tail)
    local arg = tail:match('^[ \t]+(.)')
    if arg == nil then return false end
    if find(arg, '[%-/$\'"`~\\]') then return true end
    -- A path of a drive or with a slash: `type c:\windows\win.ini`.
    local token = tail:match('^[ \t]+(%S+)')
    return find(token, '^%a:[\\/]') ~= nil or find(token, '/', 1, true) ~= nil
end

-- command_at reads the word at `position` and decides whether it is a command being run.
local function command_at(text, position, newline, backtick)
    local rest = text:sub(position, position + 200)
    rest = rest:gsub('^[%s%(%{!]+', '')
    local token = rest:match('^[%w_%./\\\'"$@%-]+')
    if not token then return nil end
    local after = rest:sub(#token + 1)
    -- Quotes, backslashes and `$@` inside a word are how `c'a't` or `c\at` hide a command.
    local word = token:gsub('[\'"\\]', ''):gsub('%$@', ''):gsub('^.*/', '')
    word = word:gsub('%.exe$', ''):gsub('%.sh$', ''):gsub('%.bat$', ''):gsub('%.cmd$', '')
    if word == '' or find(after, '^=') then return nil end
    if STRONG[word] and not newline and argument_like(after, word) then return word end
    -- Inline code in a text (`echo $HOME`) is written between backticks too: only a strong command counts there.
    if (WEAK[word] and not backtick or STRONG[word]) and weak_argument(after) then return word end
    return nil
end

return {
    id = 'cmd_injection',
    attack = 'command_injection',
    steps = { 'url', 'html', 'escapes', 'nul', 'lower' },
    kinds = common.kinds(common.WIDE),
    check = function(view, item)
        -- A line break in a one-line value is an injection by itself; in a text body it is only a new line.
        local multiline = item.kind == 'body' or item.kind == 'form' or item.kind == 'json_value'
        local fixed, at = common.first(view, FIXED)
        if fixed then return common.around(view, at) end
        local position, rounds = 1, 0
        while rounds < 512 do
            local found = find(view, SEPARATORS, position)
            local sub_shell = find(view, '$(', position, true)
            if sub_shell and (not found or sub_shell < found) then found = sub_shell end
            if not found then return nil end
            rounds = rounds + 1
            local char = view:sub(found, found)
            local after = found + (char == '$' and 2 or 1)
            -- `&&` and `||`: the command starts after the pair.
            if view:sub(after, after) == char and char ~= '$' then after = after + 1 end
            if command_at(view, after, multiline and (char == '\n' or char == '\r'), char == '`') then
                return common.around(view, found)
            end
            position = after
        end
        return nil
    end,
}
