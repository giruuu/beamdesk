#!/bin/sh
set -eu
unset CDPATH
dir=$(cd "$(dirname "$0")" && pwd)
exec "$dir/BeamDesk.app/Contents/MacOS/beamdesk" "$@"
