#!/bin/sh
# Starts the sshd the end-to-end test backs up to: 127.0.0.1:2222, public keys only, only the keys in
# <dir>/authorized_keys (left empty), only the user running this script, with the sftp subsystem. sshd runs as root
# through sudo, as it wants to; openssh-server is installed if sshd is missing. Before returning, a throwaway key
# proves an sftp login works, then is removed. Usage: tools/e2e-sshd.sh <dir>
set -eu
dir=${1:?usage: tools/e2e-sshd.sh <dir>}
sshd=/usr/sbin/sshd
user=$(id -un)
if [ ! -x "$sshd" ]; then
  sudo apt-get update -qq
  sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq openssh-server
fi
mkdir -p "$dir"
dir=$(cd "$dir" && pwd)
ssh-keygen -q -t ed25519 -N '' -f "$dir/host_key"
ssh-keygen -q -t ed25519 -N '' -f "$dir/check_key"
cat > "$dir/sshd_config" <<EOF
ListenAddress 127.0.0.1
Port 2222
HostKey $dir/host_key
PidFile $dir/sshd.pid
AuthorizedKeysFile $dir/authorized_keys
AuthenticationMethods publickey
PubkeyAuthentication yes
PasswordAuthentication no
KbdInteractiveAuthentication no
UsePAM yes
StrictModes no
AllowUsers $user
Subsystem sftp internal-sftp
EOF
cp "$dir/check_key.pub" "$dir/authorized_keys"
chmod 600 "$dir/authorized_keys"
sudo mkdir -p /run/sshd
sudo "$sshd" -t -f "$dir/sshd_config"
sudo "$sshd" -f "$dir/sshd_config" -E "$dir/sshd.log"
ok=no
for _ in $(seq 50); do
  if echo pwd | sftp -q -b - -P 2222 -F /dev/null -i "$dir/check_key" -o BatchMode=yes -o IdentitiesOnly=yes \
    -o IdentityAgent=none -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null "$user@127.0.0.1" >/dev/null
  then
    ok=yes
    break
  fi
  sleep 0.2
done
: > "$dir/authorized_keys"
rm -f "$dir/check_key" "$dir/check_key.pub"
if [ "$ok" != yes ]; then
  echo "no sftp login on 127.0.0.1:2222; sshd log:" >&2
  sudo cat "$dir/sshd.log" >&2
  exit 1
fi
echo "sshd on 127.0.0.1:2222 for $user, keys from $dir/authorized_keys"
