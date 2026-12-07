-- want: M3201 5:61
-- An exit code is 0 to 255; the error points at the second entry.
return {
  nodes = {
    a = { uses = "sh", retry = { on = { "class:transient", "exit:300" } } },
  },
}
