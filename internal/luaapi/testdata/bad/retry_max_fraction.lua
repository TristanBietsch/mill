-- want: M3004 5:40
-- retry.max is a whole number.
return {
  nodes = {
    a = { uses = "sh", retry = { max = 1.5 } },
  },
}
