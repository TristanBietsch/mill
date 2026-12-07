-- want: M3201 5:45
-- exp takes 2 or 3 arguments.
return {
  nodes = {
    a = { uses = "sh", retry = { backoff = "exp(2s)" } },
  },
}
