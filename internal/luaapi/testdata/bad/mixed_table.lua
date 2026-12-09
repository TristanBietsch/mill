-- want: M2120 5:31
-- One table with list items and named keys.
return {
  nodes = {
    a = { uses = "sh", with = { "x", run = "echo" } },
  },
}
