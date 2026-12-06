#!/bin/sh
# The mock host of the simulation (sim.py): walk.py starts this by absolute
# path. It writes the environment it got to the env folder next to the
# scenario file, before python3 starts (the python3 shim of macOS adds
# variables of its own), then runs simhost.py.
if [ -n "${MCP_HOST_PROBE_SIM_SCENARIO:-}" ] && [ "${3:-}" != "--version" ]; then
	/usr/bin/env -0 >"$(dirname "$MCP_HOST_PROBE_SIM_SCENARIO")/env/env-${2:-x}-$$.txt"
fi
exec python3 "$(dirname "$0")/simhost.py" "$@"
