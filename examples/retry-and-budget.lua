-- A flaky step that is tried again, a step with a deadline, and a token limit.
return {
  pipeline = {
    description = "A flaky step that is tried again, a step with a deadline, and a token limit for the run. Shows retry, timeout and budget.",
    inputs = {
      state = { type = "string", default = "/tmp/mill-retry-demo", description = "A scratch file the flaky step counts its tries in" },
    },
    budget = { max_tokens = "500k" },
    outputs = { result = "${{ nodes.quick.item }}" },
  },
  nodes = {
    flaky = {
      uses = "sh",
      io = "text",
      retry = { max = 3, backoff = "fixed(200ms)", on = { "exit:7" } },
      with = {
        run = [[
n=$(cat ${{ inputs.state }} 2>/dev/null || echo 0)
n=$((n + 1))
echo $n > ${{ inputs.state }}
[ $n -ge 3 ] || exit 7
rm -f ${{ inputs.state }}
echo "passed on try $n"
]],
      },
    },
    quick = { uses = "sh", io = "text", timeout = "10s", with = { run = "cat" } },
  },
}
