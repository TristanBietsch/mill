-- want: M3001 6:24
-- The diagram holds every edge; `in` is a Lua keyword, so it needs brackets.
return {
  nodes = {
    a = { uses = "sh" },
    b = { uses = "sh", ["in"] = { "a" } },
  },
}
