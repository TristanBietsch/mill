-- want: M3201 5:39
-- retry.on is a matcher string or a list of them.
return {
  nodes = {
    a = { uses = "sh", retry = { on = 7 } },
  },
}
