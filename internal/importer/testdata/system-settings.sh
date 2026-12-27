#!/bin/bash
# shellcheck disable=SC2034 # the importer reads it
STAGES="guest-rules empty noa.guests /etc/pf.anchors/noa-guests /usr/local/libexec/guest-rules load
file-limit-sync sysctl kern.maxfiles=1048576,kern.maxfilesperproc=524288 - -"
