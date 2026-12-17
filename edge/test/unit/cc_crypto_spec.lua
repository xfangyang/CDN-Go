-- M7-02 / R-CC-03: the primitives behind signed cookies and challenge tokens.
local sha256 = require('test.unit.sha256_pure')
local crypto = require('cdn.cc.crypto')
crypto.sha256 = sha256

local function hex(raw) return crypto.hex(raw) end
local function unhex(text) return (text:gsub('%x%x', function(h) return string.char(tonumber(h, 16)) end)) end

describe('cc.crypto', function()
    it('SHA-256 matches the published vectors', function()
        assert.are.equal('e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855', hex(sha256('')))
        assert.are.equal('ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad', hex(sha256('abc')))
        assert.are.equal('248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1',
            hex(sha256('abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq')))
    end)
    it('HMAC-SHA256 matches RFC 4231', function()
        assert.are.equal('b0344c61d8db38535ca8afceaf0bf12b881dc200c9833da726e9376c2e32cff7',
            hex(crypto.hmac_sha256(string.rep('\11', 20), 'Hi There')))
        assert.are.equal('5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843',
            hex(crypto.hmac_sha256('Jefe', 'what do ya want for nothing?')))
        -- A key longer than the block size is hashed first (RFC 4231 test case 6).
        assert.are.equal('60e431591ee0b67f0d8a26aacbf5b77f8e0bc6213728c5140546040f0ee37f54',
            hex(crypto.hmac_sha256(string.rep('\170', 131), 'Test Using Larger Than Block-Size Key - Hash Key First')))
        assert.are.equal(32, #unhex('00'):rep(32))
    end)
    it('base64url round-trips and rejects non-canonical text', function()
        for _, sample in ipairs({ '', 'f', 'fo', 'foo', 'foob', 'fooba', 'foobar', '\0\255\254' }) do
            local text = crypto.b64url(sample)
            assert.is_nil(text:find('[=+/]'))
            assert.are.equal(sample, crypto.unb64url(text))
        end
        assert.are.equal('Zm9v', crypto.b64url('foo'))
        for _, bad in ipairs({ 'Zm9v=', 'Zm 9v', 'Z', 'Zm9vYh', '+/+/' }) do
            assert.is_nil(crypto.unb64url(bad), bad)
        end
    end)
    it('compares equal strings only', function()
        assert.is_true(crypto.equal('abc', 'abc'))
        assert.is_false(crypto.equal('abc', 'abd'))
        assert.is_false(crypto.equal('abc', 'ab'))
        assert.is_false(crypto.equal('abc', nil))
    end)
end)
