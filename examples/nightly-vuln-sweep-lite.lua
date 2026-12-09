-- govulncheck a Go repo, have an agent triage the findings, write a dated note.
return {
  pipeline = {
    description = "govulncheck a Go repo, have an agent triage the findings, write a dated note. Runs from cron (see examples/README.md).",
    inputs = {
      repo = { type = "string", default = "~/Documents/personal/dev/rex", description = "Go module to scan" },
      agent = { type = "string", default = "claude/haiku", description = "Agent (and model) that triages the findings" },
      notes = { type = "string", default = "~/notes", description = "Folder the dated report is written to" },
    },
    outputs = { report = "${{ nodes.write.item }}" },
  },
  nodes = {
    scan = {
      uses = "sh",
      io = "plain",
      with = {
        dir = "${{ inputs.repo }}",
        run = [[go run golang.org/x/vuln/cmd/govulncheck@v1.8.0 -format json ./... | jq -c 'select(.finding)']],
      },
    },
    -- The agent is only called when there is something to triage.
    triage = {
      uses = "agent",
      when = "${{ size(items) > 0 }}",
      with = {
        agent = "${{ inputs.agent }}",
        prompt = "Triage these govulncheck findings for ${{ inputs.repo }}. "
          .. "Say what is really reachable, what to fix first, and the exact upgrade command for each. "
          .. "If the list is empty, reply 'No findings.' "
          .. "Findings (JSON): ${{ json(items) }}",
      },
    },
    ["no-findings"] = {
      uses = "sh",
      io = "text",
      when = "${{ size(nodes.scan.items) == 0 }}",
      with = { run = "echo 'No findings.'" },
    },
    write = {
      uses = "sh",
      io = "text",
      with = {
        run = [[n=${{ json(inputs.notes) }}; case "$n" in "~/"*) n="$HOME/${n#\~/}";; esac; mkdir -p "$n" && f="$n/vuln-$(date +%F).md" && cat > "$f" && echo "$f"]],
      },
    },
  },
}
