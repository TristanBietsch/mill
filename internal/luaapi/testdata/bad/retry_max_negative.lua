-- want: M3004 5:40
-- retry.max starts at 0.
return {
  nodes = {
    a = { uses = "sh", retry = { max = -1 } },
  },
}
