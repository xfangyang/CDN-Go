-- M7-02: the challenge pages. Plain HTML with inline script and no external resources,
-- so a page works on any visitor network and a CSP-free site keeps working. Text is in
-- Chinese for zh visitors and English otherwise. Every dynamic value is escaped.
local M = {}

local TEXT = {
    zh = {
        title = '正在验证您的访问', checking = '正在验证浏览器，请稍候…', wait = '请等待 %d 秒，页面会自动继续',
        click = '点击验证', button = '我不是机器人', slide = '请把滑块拖到最右边', fail = '验证未通过，请重试。',
        noscript = '需要启用 JavaScript 才能继续访问。', ok = '验证通过', footer = '此验证用于防护恶意请求',
        captcha = '请输入图片中的字符', rotate = '请旋转图片，使其方向正确', submit = '提交', click_order = '请依次点击：',
    },
    en = {
        title = 'Verifying your visit', checking = 'Checking your browser, please wait…', wait = 'Please wait %d seconds, the page continues automatically',
        click = 'Click to verify', button = 'I am not a robot', slide = 'Drag the slider all the way to the right', fail = 'Verification failed, please try again.',
        noscript = 'JavaScript is required to continue.', ok = 'Verified', footer = 'This check protects the site from abusive requests',
        captcha = 'Enter the characters in the image', rotate = 'Rotate the image until it is upright', submit = 'Submit', click_order = 'Click in order: ',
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

-- blocked is the page of a block action that returns a page. / R-CC-02
function M.blocked(lang)
    local t = M.text(lang)
    return '<!DOCTYPE html><html lang="' .. lang .. '"><head><meta charset="utf-8"><title>403</title><style>' .. STYLE
        .. '</style></head><body><div class="box"><h3>403</h3><p>' .. M.escape(t.fail) .. '</p></div></body></html>'
end

return M
