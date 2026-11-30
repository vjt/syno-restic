#!/bin/sh
# Fallback probe: a plain CGI under /webman/3rdparty, no DSM session check (the spike measures what DSM does).
exec /var/packages/syno-restic/target/bin/syno-restic api
