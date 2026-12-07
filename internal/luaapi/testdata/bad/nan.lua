-- want: M2120 5:37
-- 0/0 is NaN, which is not data.
return {
  nodes = {
    a = { uses = "sh", with = { n = 0 / 0 } },
  },
}
