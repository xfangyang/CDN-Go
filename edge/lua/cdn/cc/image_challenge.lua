-- M7-02: the image challenges (验证码、旋转图片、滑动验证、点击验证). The pictures are
-- drawn ahead of time by the Agent (agent/internal/ccpool) into <cache_dir>-data/cc/<KIND>/;
-- the node only picks one, shows its pictures and later checks the visitor's answer with
-- the tolerance of the kind. The answer stays inside the signed token (sealed, see
-- cdn.cc.challenge) and never reaches the page. / §9.12, R-CC-03
local M = {}

local ok_json, json = pcall(require, 'cjson.safe')
if not ok_json then json = nil end

M.KINDS = { CAPTCHA = true, ROTATE = true, SLIDE = true, CLICK = true }
-- An item may be shown this many times, so a solved picture is of little use for long.
M.MAX_USES = 20
M.USE_SECONDS = 1800
-- A worker re-reads the list of items at most this often.
M.INDEX_SECONDS = 30
M.TOLERANCE_PIXELS = 5
M.TOLERANCE_DEGREES = 10
-- A person cannot answer sooner than this many seconds after the page was made.
M.MIN_DELAY = { CAPTCHA = 2, ROTATE = 1, SLIDE = 1, CLICK = 2 }

local function read_file(path)
    local file = io.open(path, 'rb')
    if not file then return nil end
    local body = file:read('*a')
    file:close()
    return body
end

local cache = {}

-- reset drops the per-worker index cache (tests, and a changed pool directory).
function M.reset() cache = {} end

local function index(env, kind)
    local entry = cache[kind]
    if entry and entry.dir == env.pool_dir and env.now - entry.at < M.INDEX_SECONDS then return entry.ids end
    local body = (env.read_file or read_file)(env.pool_dir .. '/' .. kind .. '/index')
    local ids = {}
    for id in (body or ''):gmatch('[%w]+') do ids[#ids + 1] = id end
    cache[kind] = { at = env.now, dir = env.pool_dir, ids = ids }
    return ids
end

local function number(env)
    local bytes = env.random(4)
    local a, b, c, d = bytes:byte(1, 4)
    return ((a * 256 + b) * 256 + c) * 256 + d
end

-- pick returns a prepared item of the kind, or nil when the pool is missing or empty.
function M.pick(env, kind)
    if not M.KINDS[kind] or type(env.pool_dir) ~= 'string' or env.pool_dir == '' or not json then return nil end
    local ids = index(env, kind)
    if #ids == 0 then return nil end
    local read = env.read_file or read_file
    for _ = 1, 6 do
        local id = ids[number(env) % #ids + 1]
        local uses = env.dict and env.dict:incr('pool:' .. id, 1, 0, M.USE_SECONDS) or 0
        if uses <= M.MAX_USES then
            local body = read(env.pool_dir .. '/' .. kind .. '/' .. id .. '.json')
            local item = body and json.decode(body)
            if type(item) == 'table' and item.kind == kind and type(item.answer) == 'string' and type(item.image) == 'string'
                and item.id == id then
                return item
            end
        end
    end
    return nil
end

-- matches decides whether the visitor's answer is right for the expected one.
function M.matches(kind, expected, given)
    if type(given) ~= 'string' or #given > 64 then return false end
    if kind == 'CAPTCHA' then
        return given:upper():gsub('%s', '') == expected
    elseif kind == 'CLICK' then
        return given:match('^[%d,]+$') ~= nil and given == expected
    end
    local value, target = tonumber(given:match('^%-?%d+$') or ''), tonumber(expected)
    if not value or not target then return false end
    if kind == 'SLIDE' then
        return math.abs(value - target) <= M.TOLERANCE_PIXELS
    elseif kind == 'ROTATE' then
        if value < 0 or value > 359 then return false end
        -- The picture was turned clockwise by target; the visitor turns it on by value.
        local rest = (value + target) % 360
        return math.min(rest, 360 - rest) <= M.TOLERANCE_DEGREES
    end
    return false
end

return M
