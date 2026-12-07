-- Builds nodes with a local helper and a loop. Functions may exist while
-- the file runs; none ends up in the returned table.
local function step(cmd, extra)
  local n = { uses = "sh", with = { run = cmd } }
  for k, v in pairs(extra or {}) do n[k] = v end
  return n
end

local names = { "lint", "test", "build" }
local nodes = {}
for i, name in ipairs(names) do
  nodes[name] = step(string.format("make %s # step %d", name, i), { timeout = math.max(i * 10, 15) .. "s" })
end
nodes.report = step(table.concat({ "echo", "done:", #names, "steps" }, " "))

return {
  pipeline = { description = "Steps: " .. table.concat(names, ", ") },
  nodes = nodes,
}
