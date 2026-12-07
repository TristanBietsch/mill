-- want: M3201 4:30
-- The description is text.
return {
  pipeline = { description = 42 },
  nodes = { a = { uses = "sh" } },
}
