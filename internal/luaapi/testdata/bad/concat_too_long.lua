-- want: M2120 4:1
-- table.concat past 1 MiB.
local big = string.rep("x", 1048576)
local s = table.concat({ big, big })
return { nodes = { a = { uses = "sh", with = { s = s } } } }
