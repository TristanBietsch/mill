-- want: M2120 3:1
-- A name that is not defined anywhere.
local x = undefined_name
return { nodes = { a = { uses = "sh" } } }
