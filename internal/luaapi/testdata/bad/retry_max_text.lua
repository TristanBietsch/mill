-- want: M3004 5:41
-- retry.max is a number, not text.
return {
  nodes = {
    a = { uses = "sh", retry = { max = "two" } },
  },
}
