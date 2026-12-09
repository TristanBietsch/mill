-- want: M2120 3:1
-- `os` is not in the sandbox: no clock, no env.
local now = os.time()
return { nodes = { a = { uses = "sh", with = { now = now } } } }
