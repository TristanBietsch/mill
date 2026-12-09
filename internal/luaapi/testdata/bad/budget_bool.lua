-- want: M3004 4:40
-- max_tokens is a number or text, not a boolean.
return {
  pipeline = { budget = { max_tokens = true } },
  nodes = { a = { uses = "sh" } },
}
