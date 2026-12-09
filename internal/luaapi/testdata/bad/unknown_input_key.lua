-- want: M3001 5:43
-- Inputs take type, description and default; `from` is not one.
return {
  pipeline = {
    inputs = { issue = { type = "object", from = "${{ event.issue }}" } },
  },
  nodes = { a = { uses = "sh" } },
}
