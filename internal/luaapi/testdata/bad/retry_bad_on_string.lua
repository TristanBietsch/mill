-- want: M3004 5:40
-- One matcher as text is checked like a list entry.
return {
  nodes = {
    a = { uses = "sh", retry = { on = "class:weird" } },
  },
}
