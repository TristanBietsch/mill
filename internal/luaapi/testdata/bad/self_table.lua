-- want: M2120 5:24
-- A table that contains itself.
local t = { uses = "sh" }
t.with = { me = t }
return { nodes = { a = t } }
