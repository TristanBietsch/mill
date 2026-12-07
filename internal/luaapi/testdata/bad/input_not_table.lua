-- want: M3201 4:35
-- Each input is a table with type, description and default.
return {
  pipeline = { inputs = { repo = "string" } },
  nodes = { a = { uses = "sh" } },
}
