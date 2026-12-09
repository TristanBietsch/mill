-- want: M2120 5:31
-- A key that is not text.
return {
  nodes = {
    a = { uses = "sh", with = { [true] = "yes" } },
  },
}
