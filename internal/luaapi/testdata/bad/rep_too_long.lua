-- want: M2120 3:1
-- string.rep past 1 MiB.
local s = string.rep("ab", 600000)
return { nodes = { a = { uses = "sh", with = { s = s } } } }
