-- M7-02: the challenge pages. Plain HTML with inline script and no external resources,
-- so a page works on any visitor network and a CSP-free site keeps working. Text is in
-- Chinese for zh visitors and English otherwise. Every dynamic value is escaped.
local M = {}

local TEXT = {
    zh = {
        title = '正在验证您的访问', checking = '正在验证浏览器，请稍候…', wait = '请等待 %d 秒，页面会自动继续',
        click = '点击验证', button = '我不是机器人', slide = '请把滑块拖到最右边', fail = '验证未通过，请重试。',
        noscript = '需要启用 JavaScript 才能继续访问。', ok = '验证通过', footer = '此验证用于防护恶意请求',
        captcha = '请输入图片中的字符',
        slide_puzzle = '拖动滑块，把拼图块移到缺口处', rotate = '请旋转图片，使其方向正确', submit = '提交', click_order = '请依次点击：',
    },
    en = {
        title = 'Verifying your visit', checking = 'Checking your browser, please wait…', wait = 'Please wait %d seconds, the page continues automatically',
        click = 'Click to verify', button = 'I am not a robot', slide = 'Drag the slider all the way to the right', fail = 'Verification failed, please try again.',
        noscript = 'JavaScript is required to continue.', ok = 'Verified', footer = 'This check protects the site from abusive requests',
        captcha = 'Enter the characters in the image',
        slide_puzzle = 'Drag the slider to move the piece into the gap',
        rotate = 'Rotate the image until it is upright', submit = 'Submit', click_order = 'Click in order: ',
    },
}

function M.language(accept_language)
    if type(accept_language) == 'string' and accept_language:lower():match('^%s*zh') then return 'zh' end
    return 'en'
end

function M.text(lang) return TEXT[lang] or TEXT.en end

local ESCAPES = { ['&'] = '&amp;', ['<'] = '&lt;', ['>'] = '&gt;', ['"'] = '&quot;', ["'"] = '&#39;' }
function M.escape(value) return (tostring(value):gsub('[&<>"\']', ESCAPES)) end

local STYLE = 'body{font-family:system-ui,sans-serif;background:#f5f6f8;margin:0;display:flex;align-items:center;'
    .. 'justify-content:center;min-height:100vh;color:#222}.box{background:#fff;padding:32px 40px;border-radius:8px;'
    .. 'box-shadow:0 2px 12px rgba(0,0,0,.08);max-width:420px;width:90%;text-align:center}'
    .. 'button{padding:10px 24px;font-size:16px;border:0;border-radius:6px;background:#1677ff;color:#fff;cursor:pointer}'
    .. '.s{margin:20px 0;height:40px;background:#e8e8e8;border-radius:20px;position:relative}'
    .. '.s i{position:absolute;left:0;top:0;width:40px;height:40px;border-radius:20px;background:#1677ff;cursor:grab}'
    .. 'small{color:#888;display:block;margin-top:20px}'

-- shell wraps a body and the hidden verify form every challenge posts to.
-- fields are extra form values; script runs after the form exists.
function M.shell(lang, token, back, endpoint, body, script)
    local t = M.text(lang)
    return table.concat({
        '<!DOCTYPE html><html lang="', lang, '"><head><meta charset="utf-8">',
        '<meta name="viewport" content="width=device-width,initial-scale=1">',
        '<meta name="robots" content="noindex"><title>', M.escape(t.title), '</title><style>', STYLE, '</style></head><body>',
        '<div class="box">', body, '<small>', M.escape(t.footer), '</small></div>',
        '<form id="f" method="post" action="', M.escape(endpoint), '" style="display:none">',
        '<input name="token" value="', M.escape(token), '"><input name="answer" id="a">',
        '<input name="back" value="', M.escape(back), '"></form>',
        '<noscript><p>', M.escape(t.noscript), '</p></noscript>',
        '<script>', script, '</script></body></html>',
    })
end

-- Each builder returns the page for one simple challenge type.
function M.js(lang, token, back, endpoint, spec)
    local t = M.text(lang)
    local script = string.format("var a=%d,b=%d,c=%d;document.getElementById('a').value=String(a*b+c);"
        .. "setTimeout(function(){document.getElementById('f').submit()},300);", spec.a, spec.b, spec.c)
    return M.shell(lang, token, back, endpoint, '<h3>' .. M.escape(t.title) .. '</h3><p>' .. M.escape(t.checking) .. '</p>', script)
end

function M.shield5(lang, token, back, endpoint, spec)
    local t = M.text(lang)
    local script = string.format("var n=%d,e=document.getElementById('n');var h=setInterval(function(){n--;"
        .. "e.textContent=n;if(n<=0){clearInterval(h);document.getElementById('a').value='%s';"
        .. "document.getElementById('f').submit()}},1000);", spec.seconds, spec.answer)
    return M.shell(lang, token, back, endpoint,
        '<h3>' .. M.escape(t.title) .. '</h3><p>'
        .. (M.escape(t.wait):gsub('%%d', '<b id="n">' .. spec.seconds .. '</b>')) .. '</p>', script)
end

function M.click_simple(lang, token, back, endpoint, spec)
    local t = M.text(lang)
    local script = string.format("document.getElementById('b').onclick=function(){document.getElementById('a').value='%s';"
        .. "document.getElementById('f').submit()};", spec.answer)
    return M.shell(lang, token, back, endpoint, '<h3>' .. M.escape(t.click) .. '</h3><button id="b" type="button">'
        .. M.escape(t.button) .. '</button>', script)
end

function M.slide_simple(lang, token, back, endpoint, spec)
    local t = M.text(lang)
    local script = string.format("var k=document.getElementById('k'),s=document.getElementById('s'),d=false;"
        .. "function m(x){var r=s.getBoundingClientRect(),p=Math.max(0,Math.min(x-r.left-20,r.width-40));k.style.left=p+'px';"
        .. "if(p>=r.width-40){d=false;document.getElementById('a').value='%s';document.getElementById('f').submit()}}"
        .. "k.onmousedown=function(){d=true};document.onmouseup=function(){d=false};"
        .. "document.onmousemove=function(e){if(d)m(e.clientX)};"
        .. "k.ontouchmove=function(e){m(e.touches[0].clientX)};", spec.answer)
    return M.shell(lang, token, back, endpoint, '<h3>' .. M.escape(t.slide) .. '</h3><div class="s" id="s"><i id="k"></i></div>', script)
end

-- Pages of the image challenges. item comes from the Agent's pool (agent/internal/ccpool);
-- its pictures are data: URIs, so the page needs no second request. Numbers are formatted
-- with %d so nothing from the item reaches the script as text.
local function int(value) return math.floor(tonumber(value) or 0) end

local PAGES = {}

function PAGES.CAPTCHA(lang, token, back, endpoint, item)
    local t = M.text(lang)
    local script = "var t=document.getElementById('t'),b=document.getElementById('b');"
        .. "b.onclick=function(){document.getElementById('a').value=t.value;document.getElementById('f').submit()};"
        .. "t.onkeydown=function(e){if(e.key==='Enter'){b.onclick()}};t.focus();"
    return M.shell(lang, token, back, endpoint, '<h3>' .. M.escape(t.captcha) .. '</h3><img alt="" style="max-width:100%" src="'
        .. M.escape(item.image) .. '"><p><input id="t" autocomplete="off" maxlength="8" style="font-size:18px;padding:6px;width:8em;text-align:center">'
        .. '</p><button id="b" type="button">' .. M.escape(t.submit) .. '</button>', script)
end

function PAGES.ROTATE(lang, token, back, endpoint, item)
    local t = M.text(lang)
    local script = "var i=document.getElementById('i'),r=document.getElementById('r');"
        .. "r.oninput=function(){i.style.transform='rotate('+r.value+'deg)'};"
        .. "document.getElementById('b').onclick=function(){document.getElementById('a').value=r.value;document.getElementById('f').submit()};"
    return M.shell(lang, token, back, endpoint, '<h3>' .. M.escape(t.rotate) .. '</h3><img id="i" alt="" style="max-width:100%" src="'
        .. M.escape(item.image) .. '"><p><input id="r" type="range" min="0" max="359" value="0" style="width:100%"></p>'
        .. '<button id="b" type="button">' .. M.escape(t.submit) .. '</button>', script)
end

function PAGES.SLIDE(lang, token, back, endpoint, item)
    local t = M.text(lang)
    local width, height, top = int(item.width), int(item.height), int(item.piece_y)
    local script = string.format("var W=%d,w=document.getElementById('w'),k=document.getElementById('k'),s=document.getElementById('s'),"
        .. "p=document.getElementById('p'),d=false;"
        .. "function move(x){var sr=s.getBoundingClientRect(),max=sr.width-40,pos=Math.max(0,Math.min(x-sr.left-20,max)),"
        .. "wr=w.getBoundingClientRect(),pw=wr.width*60/W;k.style.left=pos+'px';"
        .. "p.style.left=(max>0?pos/max*(wr.width-pw):0)+'px'}"
        .. "function done(){if(!d)return;d=false;var wr=w.getBoundingClientRect();"
        .. "document.getElementById('a').value=String(Math.round(parseFloat(p.style.left||'0')*W/wr.width));"
        .. "document.getElementById('f').submit()}"
        .. "k.onmousedown=function(e){d=true;e.preventDefault()};document.onmousemove=function(e){if(d)move(e.clientX)};"
        .. "document.onmouseup=done;k.ontouchstart=function(){d=true};"
        .. "k.ontouchmove=function(e){if(d){move(e.touches[0].clientX);e.preventDefault()}};k.ontouchend=done;", width)
    local body = string.format('<h3>%s</h3><div style="width:%dpx;max-width:100%%;margin:0 auto"><div id="w" style="position:relative">'
        .. '<img alt="" style="width:100%%;display:block" src="%s"><img id="p" alt="" style="position:absolute;left:0;top:%.3f%%;width:%.3f%%" src="%s">'
        .. '</div><div class="s" id="s"><i id="k"></i></div></div>', M.escape(t.slide_puzzle), width, M.escape(item.image),
        height > 0 and top / height * 100 or 0, width > 0 and 60 / width * 100 or 0, M.escape(item.piece or ''))
    return M.shell(lang, token, back, endpoint, body, script)
end

function PAGES.CLICK(lang, token, back, endpoint, item)
    local t = M.text(lang)
    local targets = {}
    for _, value in ipairs(item.targets or {}) do targets[#targets + 1] = M.escape(value) end
    local script = string.format("var W=%d,H=%d,i=document.getElementById('i'),w=document.getElementById('w'),c=[];"
        .. "i.onclick=function(e){var r=i.getBoundingClientRect(),x=(e.clientX-r.left)*W/r.width,y=(e.clientY-r.top)*H/r.height;"
        .. "c.push(Math.floor(x/40)+7*Math.floor(y/40));var m=document.createElement('b');m.textContent=String(c.length);"
        .. "m.style.cssText='position:absolute;color:#fff;background:#1677ff;border-radius:50%%;width:20px;height:20px;line-height:20px;"
        .. "font-size:12px;margin:-10px 0 0 -10px;left:'+(e.clientX-r.left)+'px;top:'+(e.clientY-r.top)+'px';w.appendChild(m);"
        .. "if(c.length===3){document.getElementById('a').value=c.join(',');document.getElementById('f').submit()}};",
        int(item.width), int(item.height))
    return M.shell(lang, token, back, endpoint, '<h3>' .. M.escape(t.click_order) .. '<b>' .. table.concat(targets, ' ')
        .. '</b></h3><div id="w" style="position:relative;display:inline-block;max-width:100%"><img id="i" alt="" '
        .. 'style="max-width:100%;display:block;cursor:crosshair" src="' .. M.escape(item.image) .. '"></div>', script)
end

-- image builds the page of an image challenge, or nil for an unknown type.
function M.image(challenge_type, lang, token, back, endpoint, item)
    local build = PAGES[challenge_type]
    if not build then return nil end
    return build(lang, token, back, endpoint, item)
end

-- blocked is the page of a block action that returns a page. / R-CC-02
function M.blocked(lang)
    local t = M.text(lang)
    return '<!DOCTYPE html><html lang="' .. lang .. '"><head><meta charset="utf-8"><title>403</title><style>' .. STYLE
        .. '</style></head><body><div class="box"><h3>403</h3><p>' .. M.escape(t.fail) .. '</p></div></body></html>'
end

return M
