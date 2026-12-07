-- want: M3201 5:53
-- Concurrency is a whole number.
return {
  nodes = {
    a = { uses = "sh", mode = "each", concurrency = 1.5 },
  },
}
