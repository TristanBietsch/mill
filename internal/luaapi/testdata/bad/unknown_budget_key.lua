-- want: M3001 4:27
-- Only max_tokens is a budget key in this version.
return {
  pipeline = { budget = { max_cost_usd = 5 } },
  nodes = { a = { uses = "sh" } },
}
