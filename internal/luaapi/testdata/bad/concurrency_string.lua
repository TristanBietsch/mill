-- want: M3201 5:54
-- Concurrency is a number, not text.
return {
  nodes = {
    a = { uses = "sh", mode = "each", concurrency = "4" },
  },
}
