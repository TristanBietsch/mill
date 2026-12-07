-- want: M3201 4:40
-- max_tokens starts at 1.
return {
  pipeline = { budget = { max_tokens = 0 } },
  nodes = { a = { uses = "sh" } },
}
