-- want: M3001 5:24
-- `runner` is not a node key in this version.
return {
  nodes = {
    a = { uses = "sh", runner = "local" },
  },
}
