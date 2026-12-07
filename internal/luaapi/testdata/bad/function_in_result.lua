-- want: M2120 5:37
-- A function may exist while the file runs, but not in the result.
return {
  nodes = {
    a = { uses = "sh", with = { f = function() return 1 end } },
  },
}
