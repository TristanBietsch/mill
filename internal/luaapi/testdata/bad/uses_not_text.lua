-- want: M3004 5:18
-- `uses` is text, not a list.
return {
  nodes = {
    a = { uses = { "sh" } },
  },
}
