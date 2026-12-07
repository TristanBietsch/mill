-- want: M3201 5:40
-- retry.max stops at 20.
return {
  nodes = {
    a = { uses = "sh", retry = { max = 21 } },
  },
}
