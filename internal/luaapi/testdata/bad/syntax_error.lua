-- want: M2120 5:3
-- A missing comma between two fields; the error points at the next token.
return {
  nodes = { a = { uses = "sh" } }
  pipeline = {},
}
