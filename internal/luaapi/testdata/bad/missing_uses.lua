-- want: M3002 6:5
-- Every node needs `uses`; the error points at the node's ID.
return {
  nodes = {
    a = { uses = "sh" },
    ["keep-big"] = { with = { run = "echo" } },
  },
}
