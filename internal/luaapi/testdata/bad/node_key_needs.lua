-- want: M3001 6:24
-- The diagram holds every edge, not `needs`.
return {
  nodes = {
    a = { uses = "sh" },
    b = { uses = "sh", needs = { "a" } },
  },
}
