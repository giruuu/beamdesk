#!/bin/sh
set -eu
dir=$(cd "$(dirname "$0")" && pwd)
exec "$dir/BeamDesk.app/Contents/MacOS/beamdesk" "$@"
