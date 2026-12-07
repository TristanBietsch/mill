-- want: M3201 5:53
-- Concurrency stops at 1024.
return {
  nodes = {
    a = { uses = "sh", mode = "each", concurrency = 2000 },
  },
}
