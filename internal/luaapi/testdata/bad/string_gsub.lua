-- want: M2120 3:1
-- Pattern functions are refused: no time bound.
local s = string.gsub("a-b", "-", "_")
return { nodes = { a = { uses = "sh", with = { s = s } } } }
