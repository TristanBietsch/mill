-- want: M2120 5:40
-- A list with a hole at item 2.
return {
  nodes = {
    a = { uses = "sh", with = { argv = { "a", nil, "c" } } },
  },
}
