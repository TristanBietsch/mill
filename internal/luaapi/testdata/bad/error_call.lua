-- want: M2120 3:1
-- error() stops the file; the line is where error() is called.
local function need(v) if not v then error("need a value") end return v end
local n = need(nil)
return { nodes = { a = { uses = "sh", with = { n = n } } } }
