-- want: M3004 5:44
-- retry.backoff is text, not a list.
return {
  nodes = {
    a = { uses = "sh", retry = { backoff = { 1 } } },
  },
}
