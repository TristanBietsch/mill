-- want: M2120 5:37
-- 1/0 is infinite, which is not data. (math.huge is finite in gopher-lua.)
return {
  nodes = {
    a = { uses = "sh", with = { n = 1 / 0 } },
  },
}
