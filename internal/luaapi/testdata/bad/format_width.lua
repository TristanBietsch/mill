-- want: M2120 3:1
-- A width of three digits.
local s = string.format("%100d", 1)
return { nodes = { a = { uses = "sh", with = { s = s } } } }
