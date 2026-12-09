-- Items in on stdin, through jq, filtered, out on stdout.
return {
  pipeline = {
    description = [[Items in on stdin, through jq, filtered, out on stdout. `printf '{"n":1}\n{"n":2}\n{"n":3}\n' | mill run examples/pipe-demo.mmd --stdin`]],
  },
  nodes = {
    scale = { uses = "sh", io = "plain", with = { run = "jq -c '{n: (.n * 10)}'" } },
    ["keep-big"] = { uses = "sh", io = "plain", with = { run = "jq -c 'select(.n >= 20)'" } },
    print = { uses = "stdout" },
  },
}
