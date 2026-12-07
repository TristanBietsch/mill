-- want: M2120 4:1
-- A `..` chain of 20 values; the limit is 16.
local x = "a"
local s = x .. x .. x .. x .. x .. x .. x .. x .. x .. x .. x .. x .. x .. x .. x .. x .. x .. x .. x .. x
return { nodes = { a = { uses = "sh", with = { s = s } } } }
