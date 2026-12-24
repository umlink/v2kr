#!/bin/sh
# Double-click launcher for the v2kr local web interface.
# Keep this file next to the v2kr binary and the bin/ directory.
cd "$(dirname "$0")" || exit 1
exec ./v2kr serve
