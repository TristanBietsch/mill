-- want: M2120 3:1
-- `coroutine` is not in the sandbox.
local co = coroutine.create(tostring)
return { nodes = { a = { uses = "sh" } } }
