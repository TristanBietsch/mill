-- want: M3201 5:53
-- Concurrency starts at 1.
return {
  nodes = {
    a = { uses = "sh", mode = "each", concurrency = 0 },
  },
}
