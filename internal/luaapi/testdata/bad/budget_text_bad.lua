-- want: M3201 4:41
-- `lots` is not a count.
return {
  pipeline = { budget = { max_tokens = "lots" } },
  nodes = { a = { uses = "sh" } },
}
