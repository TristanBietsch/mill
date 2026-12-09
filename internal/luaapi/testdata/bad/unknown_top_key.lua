-- want: M3001 5:3
-- `pipeline` and `nodes` are the only top keys.
return {
  nodes = { a = { uses = "sh" } },
  extra = true,
}
