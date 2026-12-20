# Running Wonderland Gonline with systemd (per-user)

These units run as your own user, from `~/Wonderland-Gonline`, so they work
for any local account without editing paths.

## Install

```bash
cd ~/Wonderland-Gonline
mkdir -p ~/.config/systemd/user
cp deploy/wonderland-gonline.service deploy/wonderland-backup.service deploy/wonderland-backup.timer ~/.config/systemd/user/
```

Create the admin token file (keep it private):

```bash
printf 'WONDERLAND_ADMIN_TOKEN=%s\n' "$(openssl rand -hex 32)" > ~/.config/wonderland-gonline.env
chmod 600 ~/.config/wonderland-gonline.env
```

> If the server already runs with a token, copy that existing token into
> this file instead of generating a new one, or the admin panel will
> reject the old one.

## Enable

```bash
systemctl --user daemon-reload
systemctl --user enable --now wonderland-gonline.service
systemctl --user enable --now wonderland-backup.timer
sudo loginctl enable-linger "$USER"   # start at boot, before login
```

## Useful commands

```bash
systemctl --user status wonderland-gonline
journalctl --user -u wonderland-gonline -f
systemctl --user restart wonderland-gonline
systemctl --user start wonderland-backup.service   # back up right now
```

Backups land in `~/Wonderland-Gonline/var/backups/`; copies older than
7 days are deleted automatically.
