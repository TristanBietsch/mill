-- Every node key, each with a valid value.
return {
  nodes = {
    review = {
      uses = "agent",
      with = { prompt = "Review ${{ item.diff }}", tags = { "a", "b" }, n = 3, ok = true, ratio = 0.5 },
      model = "sonnet",
      mode = "each",
      concurrency = 4,
      when = "${{ inputs.enabled }}",
      on_error = "continue",
      io = "envelope",
      retry = { max = 3, backoff = "exp(2s, x2, max 5m)", on = "class:transient" },
      timeout = "30m",
    },
  },
}
