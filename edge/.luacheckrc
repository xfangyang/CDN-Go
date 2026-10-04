std = "luajit"
max_line_length = 120
files["lua/cdn/fingerprint.lua"] = { globals = { "ngx" } }
files["test/unit/**/*.lua"] = { std = "luajit+busted" }
