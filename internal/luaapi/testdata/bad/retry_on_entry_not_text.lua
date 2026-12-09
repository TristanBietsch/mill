-- want: M3004 5:41
-- Each retry.on entry is text.
return {
  nodes = {
    a = { uses = "sh", retry = { on = { { 1 } } } },
  },
}
