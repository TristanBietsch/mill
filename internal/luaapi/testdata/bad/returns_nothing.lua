-- want: M2120 5:1
-- Builds the table but forgets to return it.
local spec = {
  nodes = { a = { uses = "sh" } },
}
