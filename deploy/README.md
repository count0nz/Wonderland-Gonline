# Running Wonderland Gonline with systemd (system service)

These units run as a dedicated `wonderland` system user from
`/opt/wonderland-gonline`, managed with `sudo systemctl`. They start at boot
without anyone logging in.

## Install

Create the system user and install the server:

```bash
sudo useradd --system --home-dir /opt/wonderland-gonline --shell /usr/sbin/nologin wonderland
sudo git clone <this repository> /opt/wonderland-gonline
cd /opt/wonderland-gonline
sudo mkdir -p bin var
sudo go build -o bin/wonderland ./cmd/wonderland
sudo cp config.example.json config.local.json   # then edit to suit
sudo chown -R wonderland:wonderland /opt/wonderland-gonline
sudo cp deploy/wonderland-gonline.service deploy/wonderland-backup.service deploy/wonderland-backup.timer /etc/systemd/system/
```

Create the admin token file (keep it private):

```bash
printf 'WONDERLAND_ADMIN_TOKEN=%s\n' "$(openssl rand -hex 32)" | sudo tee /etc/wonderland-gonline.env >/dev/null
sudo chown root:wonderland /etc/wonderland-gonline.env
sudo chmod 640 /etc/wonderland-gonline.env
```

> If the server already runs with a token, copy that existing token into
> this file instead of generating a new one, or the admin panel will
> reject the old one.

## Enable

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now wonderland-gonline.service
sudo systemctl enable --now wonderland-backup.timer
```

## Useful commands

```bash
sudo systemctl status wonderland-gonline
sudo journalctl -u wonderland-gonline -f
sudo systemctl restart wonderland-gonline
sudo systemctl start wonderland-backup.service   # back up right now
```

Backups land in `/opt/wonderland-gonline/var/backups/`; copies older than
7 days are deleted automatically.
