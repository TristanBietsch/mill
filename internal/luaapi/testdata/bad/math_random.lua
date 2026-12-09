-- want: M2120 3:1
-- math.random is refused: a spec file gives the same result every time.
local n = math.random(10)
return { nodes = { a = { uses = "sh", with = { n = n } } } }
