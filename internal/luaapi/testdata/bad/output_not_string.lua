-- want: M3201 4:36
-- An output is a CEL expression string.
return {
  pipeline = { outputs = { count = 5 } },
  nodes = { a = { uses = "sh" } },
}
