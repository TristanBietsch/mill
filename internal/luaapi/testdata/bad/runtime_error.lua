-- want: M2120 4:1
-- Indexing a nil value fails while the file runs.
local t = {}
local x = t.missing.field
return { nodes = { a = { uses = "sh", with = { x = x } } } }
