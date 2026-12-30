# MCAdmin

Web administration of Minecraft servers with modpacks. One installation looks after any number of instances, each with its
own modpack, version of the game, Java, worlds, mods and rules. They share one port and one of them runs at a time.
The interface is in English and Czech.

## Features

* **Instances**: modpacks from **CurseForge**, **Feed the Beast** and **Modrinth** are downloaded and prepared in the browser,
  or uploaded as an archive (server pack, exported pack, `.mrpack`). Also vanilla with every **snapshot and pre-release**,
  and empty instances with NeoForge, Forge, Fabric or Quilt. Copy, change, move to another version of the pack and back
* **Java**: the right version for every instance is downloaded from Adoptium by itself. More versions live side by side
* **Mods**: add, remove, switch off and update single mods, with dependencies. A mod is checked before it is added: version of the
  game, loader, dependencies, duplicates. Mods can be uploaded from a computer
* **Catalogue of mods** with descriptions and pictures, kept in the database, loaded by hand or by a plan
* **Files**: every configuration of the game and its mods is edited in the browser, with search inside of files
* **Overview**: who is here, life and food, the world, state of the instance, joining address
* **Live game**: the world, players, creatures and things as they move right now, drawn by the browser from above, or in the
  **first person in 3D**. An editor works on the running game: blocks, liquids, colours, redstone, copying, undo, chests, signs,
  creatures and things. The **admin panel** (Alt+Q) puts every page beside the world
* **Editor of data (NBT)** of blocks, creatures, things, players and files such as `level.dat`: a tree with explanations, or
  text. It suggests names and values that fit, warns about mistakes and writes only what has changed. From 2D and from 3D
* **Performance**: every block and creature is measured, with its time in a tick (µs/t) and colour right in the world, in 2D and 3D.
  Each slow block tells what it does, why, and which of its settings helps
* **Scan and optimize**: finds settings of slow blocks, proposes better values that you can change, copies the world, writes
  them, measures again, and gives everything back by one button
* **Inventory and items** in the 3D walk like NEI, with recipes and uses of the game and mods
* **Search for items** in all chests, **map** of all dimensions with claimed and loaded chunks of all teams, **world**: time, weather, difficulty, bosses, rules of the game
* **Players**: everybody who has ever been here, with visits, addresses, notes, roles, bans, inventory. Give, heal, teleport,
  effects, levels, modes, kick, ban by name or address. **Operators and the whitelist** of the game by a click
* **Chat**, **console**, **messages** with ready looks and automatic messages, **rules** with switches, **own roles** with powers in
  the game, **warnings**, votes, contests, planned restarts and new worlds
* **Worlds**: named saves, automatic copies, upload, download, new worlds
* **Status** of the machine with charts for up to 90 days
* **Backups** of all instances in one encrypted file, sent to a folder, SFTP, SCP, FTPS, FTP or a Windows share
* **Records** of what administrators did, more **administrators**, signed **updates** from GitHub

## Requirements

* AlmaLinux 9 or newer (or Rocky Linux, RHEL) on x86_64, with systemd and access to its package repositories.
  The installer adds everything that is missing
* Memory and disk for your modpacks: usually 6 to 12 GB of memory for the running one and 1 to 5 GB of disk for each
* Access to the services that you want to use: `piston-meta.mojang.com` and `piston-data.mojang.com`, `api.adoptium.net` with
  `github.com`, `maven.neoforged.net`, `maven.minecraftforge.net`, `meta.fabricmc.net`, `meta.quiltmc.org`,
  `api.feed-the-beast.com`, `api.curseforge.com`, `api.modrinth.com` and their download servers
* CurseForge needs a **free API key** from [console.curseforge.com](https://console.curseforge.com). Enter it on the page **Updates**.
  Feed the Beast and Modrinth need none

The game, loaders and mods are not part of the package. You accept the [EULA of Minecraft](https://aka.ms/MinecraftEULA) for every instance.

Minecraft 1.13 and newer can be controlled completely. For older versions the console, files, mods, worlds and backups work.
Measuring needs 1.14.4, times of single blocks need 1.17.

## Installation

Download the newest package from the directory [release](release), then as root:

    tar xzf MCAdmin-VERSION.tar.gz
    cd MCAdmin-VERSION
    ./install

The installer asks for the web address and its aliases, the directory for instances, the port of the game (25565), the first administrator
and the firewall. It installs nginx and MariaDB, creates the database, a self-signed certificate and the user `minecraft`
unless it exists, and starts the service `mcadmin`. It can be run again if it was interrupted.

    ./install --help       all options
    ./install --upgrade    offline upgrade, see below

Then sign in and press **New instance** on the page **Instances**.

### Existing servers

A server that is already on the machine can be taken over with its world, mods and configuration. First look what would
be done, nothing is changed without `--yes`:

    /opt/MCAdmin/bin/mcadmin import /opt/minecraft/atm10 --name "All the Mods 10"
    /opt/MCAdmin/bin/mcadmin import /opt/minecraft/atm10 --name "All the Mods 10" --stop atm10.service --yes

`--stop` stops and disables the old service first, so that the world is saved and the port is free. The files are copied and
the original directory stays. `--move` moves them instead, which needs no space. `--memory MB` and `--java N` choose other
values than those found in the scripts of the server.

### Firewall and port

The installer opens the ports 80 and 443 and the port of the game. The game listens on IPv4 and IPv6. An iptables firewall
that already runs gets only the missing rules, firewalld can be kept or replaced.

## Updates

### From the web interface

Open **Updates** and press **Check for updates**. All newer versions are offered with their changes. Game servers keep
running and players notice nothing. The machine needs access to `raw.githubusercontent.com` over HTTPS. A new release can
take about five minutes to appear.

The page also contains the address of the release directory. Change it only if the releases move.

Every release is signed with an Ed25519 key. The public key is part of the installed program, and nothing is installed
unless the signatures of the list of releases, of the package and of the checksums inside it are valid.

Version 1.0.0 has another key. Upgrade it once by hand, as described below, to switch these updates on.

### By hand, offline

Unpack the new package and run as root:

    ./install --upgrade

It asks nothing and does not check the signature, only whether the package is complete. This way always works, also after
the release key has been replaced. To check a package yourself:

    openssl pkeyutl -verify -rawin -pubin -inkey src/release.pub \
        -in MCAdmin-VERSION.tar.gz -sigfile MCAdmin-VERSION.tar.gz.sig

Both ways keep settings, database, certificate and administrators. The previous program, database and system files are
backed up first and restored if anything fails.

### Modpacks and mods

**Instances → Change version** moves an instance to another version of its modpack, of its loader, or of the game. The new version is
prepared aside first. A copy of the world is made, own mods and settings of the server stay, configuration comes from the
new pack. The previous version is kept until the next change and **Go back** returns it.

### Regular checks

MCAdmin can look for new versions every day or every week. They appear as a number in the menu. Nothing is installed
without a click. The checks are off by default.

## Performance

**Performance → Measure** asks the game to measure itself. Measure while somebody plays: an empty game moves no creatures and machines. Every block that works and every creature is timed for 10 to 120
seconds, then the profiler of the game itself runs for ten more. Switch on **Colours in the live game** to see the results in
the world: green costs nothing, red a lot. The key `H` switches the colours, `C` or the right button on a block tells why it
is slow: what the game was seen doing for it, what to do about it, and its own settings.

**Scan and optimize** looks for such settings in all slow blocks:

* Settings of LaserIO, Integrated Dynamics and its family, and Super Factory Manager are known with the limits that players have.
* Other settings are recognized by their names, such as `interval` or `delay`. They are marked as uncertain and never chosen by
  themselves. Values that change on their own are left out.
* Numbers in configuration files of mods are offered separately, because they change the whole server.

Every value can be changed or left out, and **Always use** remembers your own one for the next time. The world is copied, the new
values are written and read again, because a block may limit them. Then the game is measured once more. **Give the original
values back** needs no copy of the world. What somebody has changed in the meantime stays.

Single blocks are measured by `meter.jar`, a Java agent that sleeps in the game. Only during a measurement it adds a clock to two
methods, and removes it afterwards. It can be switched off in the properties of an instance.

## The live game in the browser

The server sends compressed pieces of the world as they are on the disk, everything is unpacked and drawn by your computer.
Players do not need anything. Honestly said:

* The 3D walk is **not a real player**: a browser cannot join a game with Java mods. Changes are made by commands of the game. Players
  see you as a figure with your name.
* Recipes are read from files of the game, mods, KubeJS data and datapacks. What scripts or programs of mods add while the game
  starts is not there. Skins are downloaded by the server from Mojang and kept for a day.
* From above, creatures are shown by the faces of their models and stores (chests, barrels, …) by a frame. The right button on a
  store opens it or goes to it in 3D, also when more of them are one above another. The button with a chest hides them.
* **Claims** on the map: "loaded" are chunks loaded permanently, the dashed line is what the game loads around players.
  The menu **⋯** of a team or of `/forceload` gives all its chunks to a player, loads them or stops loading them.
  Claims of FTB Chunks are changed right on the map: choose a tool and drag over chunks, or press the right button. It goes through
  commands of the mod, so the limit of the owner counts; extra chunks are given in the menu of the team, while the player is in the
  game. **Keep loaded** uses the command `/forceload` of the game and works without the mod; chosen for a player, the chunks are claimed
  for them too, and while somebody of the team is in the game, the mod is told as well, so that it shows on their map. Claims of other mods are only shown.
* The left button only moves a map, the right one opens a menu (a tap on a touch screen): go there in 3D, bring a player there, watch the place. **Move to a place on the
  map** in the menu of a player or a creature waits for a click on the map or on the small map.
* Operators, the whitelist and bans belong to one instance and are on its page **Access**. Players and roles are common.
* Keys, buttons of the mouse, its sensitivity and inverted axes are set by **Controls** in the walk. They belong to your account.
* What players build appears after the game saves the world, about every 20 seconds while somebody watches. Players and creatures move at once.
* Pictures of blocks and things come from the game itself (one click on the page **Updates**) and from the installed mods. Blocks
  have their real models, also those of mods. Models of creatures are read from programs of the game and mods (nothing of them is
  run) and from files of GeckoLib. What a mod draws in its own special way, and creatures whose model or picture cannot be told by
  its name, stay simplified. For versions before 26.1 the list of names of the game is downloaded from Mojang.
* The power **Flying** needs NeoForge for Minecraft 1.21 or newer. It does not change the mode of the game.

## Commands of players

Players can write these into the chat of the game, unless it is switched off on the page **Rules**. The Czech names always work too.

    !help  !rules  !message  !players  !time  !version        !pomoc  !pravidla  !zprava  !hraci  !cas  !verze
    !contest                                        !soutez
    !votekick NAME  !voteday  !votenight  !voterain  !votesun, then !yes or !no (!ano, !ne)

Moderators:

    !kick NAME REASON   !ban NAME REASON   !warn NAME TEXT   !say TEXT

Server admins can also use:

    !console COMMAND  !save  !day  !night  !rain  !sun  !tp NAME  !bring NAME  !heal NAME
    !give NAME COUNT ITEM  !boss NAME  !butcher

The rights of roles work from addresses that an administrator has confirmed on the page **Players**, because names are not
verified when `online-mode` is off. A role can allow every address.

## Backups

The page **Backups** makes one file with everything that is needed to build the machine again: the database (settings,
administrators, history), and **all instances** with their mods, configuration and current worlds, saved at that moment. Named
saves are in it too, automatic copies are optional. Versions of Java, the catalogue of mods, logs, the HTTPS certificate with its
key, the firewall and the users of the system are not in it. Large modpacks make a large file: the machine needs free space
for one whole backup.

**Password.** Every backup is locked with AES-256 before it is written anywhere. Nobody can open it without the password,
so keep it outside this machine too. The format is the one of `openssl enc`.

**Places.** A folder on this machine, SFTP, SCP, FTPS, FTP or a Windows share. SSH servers are recognized by their key,
FTPS servers by their certificate, and nothing is sent when it has changed. The folder `/var/backups/MCAdmin` is
prepared. Another folder must belong to the user `minecraft`; outside of `/var/backups`, `/srv`, `/mnt` and `/media` the
service needs a permission too:

    systemctl edit mcadmin.service

    [Service]
    ReadWritePaths=/data/backups

**Restore.** Use *Restore from a file* in the browser, or as root:

    /opt/MCAdmin/bin/mcadmin restore FILE          shows what is in the backup
    /opt/MCAdmin/bin/mcadmin restore FILE --yes    restores it

The current state is saved first. A file `RESTORE.md` with the steps for a new machine lies next to every backup.

## Other addresses

The web interface can answer to more names than the one given to the installer. As root:

    /opt/MCAdmin/bin/mcadmin alias                       list of addresses
    /opt/MCAdmin/bin/mcadmin alias add mc.example.com
    /opt/MCAdmin/bin/mcadmin alias remove mc.example.com

All addresses share one certificate, so it must contain every name (subject alternative names). The command never changes
the certificate, it only warns about a missing name. Upgrades keep the aliases. The names have to lead to this machine in DNS.

## Certificate

Replace these files and reload nginx:

    /etc/MCAdmin/tls/server.crt    certificate including intermediate certificates
    /etc/MCAdmin/tls/server.key    private key
    systemctl reload nginx

## Administration

Create an administrator or reset a forgotten password (type the password and press Enter):

    /opt/MCAdmin/bin/mcadmin set-password NAME

Services and logs:

    /opt/MCAdmin/bin/mcadmin servers     list of servers with their IDs
    systemctl status mcadmin
    systemctl status mcadmin-server@ID
    journalctl -u mcadmin -u "mcadmin-server@*" -u "mcadmin-update@*"

## How it works

* `mcadmin.service` is the web service behind nginx. Every instance is a unit `mcadmin-server@ID.service`. It starts the
  game and saves the world before it ends it. After a boot `mcadmin-autostart.service` starts the chosen one.
* A bridge beside the game controls it by its remote console on a random local port with a new password for every start, and
  by its log. Long commands go to the console of the game. No mod is needed.
* The web service runs as the user `minecraft` without other rights. It may only start, stop and restart its instances
  and start a signed update, which runs as root and downloads and verifies the release itself.

## Security notes

* Only signed-in administrators can use the interface. Every administrator has full control over all instances, including
  uploading of mods, and mods are programs that run on the server.
* Passwords of administrators are stored as Argon2id hashes. Repeated failed sign-ins are blocked for 10 minutes.
* Modpacks from the internet run on your machine. The unit limits them to the directory of instances.
* The history of players keeps names, addresses, times of visits and the chat for one year. The period can be changed on
  the page **Players** under **Storage**. These are personal data: tell your players about it.

## Files

    /opt/MCAdmin                                      program, web files and meter.jar
    /opt/minecraft-servers/servers/ID                 an instance: instance.json, worlds with copies, ticks with measurements
    /opt/minecraft-servers/servers/ID/game            the directory of the game: mods, config, world
    /opt/minecraft-servers/java/VERSION               versions of Java
    /opt/minecraft-servers/assets                     pictures of blocks and things
    /opt/minecraft-servers/optimize-rules.json        your own values for the optimization
    /etc/MCAdmin                                      configuration and certificate
    /etc/nginx/conf.d/MCAdmin.conf                    web server
    /etc/systemd/system/mcadmin*.service              services
    /etc/polkit-1/rules.d/50-MCAdmin.rules            permission to control the instances
    /var/lib/MCAdmin                                  key of stored passwords, state of the last update
    /var/backups/MCAdmin                              a place for backups

## Development

    cd src && go vet . && go test .     tests of the web service
    ./build.sh                          unsigned package in dist/, needs only Go
    meter/build.sh                      compiles meter/meter.jar again, needs a JDK and the library ASM
    tools/release.sh --help             signed release in release/

`src/release.pub` is the public part of the release key. To use another key, make it outside of the repository and put its
public part there:

    openssl genpkey -algorithm ed25519 -out /safe/place/release.key
    openssl pkey -in /safe/place/release.key -pubout -out src/release.pub

## Removal

    systemctl disable --now mcadmin mcadmin-autostart
    systemctl stop "mcadmin-server@*"
    rm -rf /opt/MCAdmin /etc/MCAdmin /var/lib/MCAdmin /etc/systemd/system/mcadmin*.service \
           /etc/polkit-1/rules.d/50-MCAdmin.rules /etc/nginx/conf.d/MCAdmin.conf
    systemctl daemon-reload; systemctl reload nginx
    mariadb -e "DROP DATABASE mcadmin; DROP USER 'mcadmin'@'localhost'"

Instances stay in `/opt/minecraft-servers`, backups in `/var/backups/MCAdmin`. Close the ports in the firewall yourself.

## License

MIT, see [LICENSE.md](LICENSE.md). Other parts are listed in [THIRD-PARTY.md](THIRD-PARTY.md).

NOT AN OFFICIAL MINECRAFT PRODUCT. NOT APPROVED BY OR ASSOCIATED WITH MOJANG OR MICROSOFT. MCAdmin is also not made or endorsed
by CurseForge, Feed the Beast, Modrinth or authors of loaders and mods.
