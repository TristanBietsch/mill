-- want: M3001 4:35
-- Triggers (`on`) are not a key in this version.
return {
  pipeline = { description = "x", on = { manual = true } },
  nodes = { a = { uses = "sh" } },
}
