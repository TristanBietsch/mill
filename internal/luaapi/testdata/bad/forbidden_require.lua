-- want: M2120 3:1
-- `require` is not in the sandbox.
local m = require("helpers")
return { nodes = { a = { uses = "sh" } } }
