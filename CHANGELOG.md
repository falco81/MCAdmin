# Changelog

## 1.1.4 (2026-12-30)

* Pictures and models of mods are prepared in the background as soon as the instance is connected. Leaving or reloading a page threw the
  whole work away before and it began again, so maps and the live game stayed empty for minutes after an update
* The preparation uses more threads (at most a half of the processor) and does not wait for the disk after every small file. Its progress is shown
* Maps are drawn again only when colours of blocks have changed, not after every update
* The list of blocks and items is kept by the browser, so pages open faster
* Finding out the kind of renamed creatures leaves room for other commands of the console
* The panel Performance in the live game does not show the word "null". Item frames have their picture in the view from above

## 1.1.3 (2026-12-30)

* Performance: the length of a tick was counted with the waiting for the next one, so a game with nothing to do showed 50 ms and
  99 %. Only the work is counted now. Old measurements are counted again when they are opened
* Performance in the live game: the panel failed while a measurement was running, so nothing appeared and the next click said
  "busy". It shows the progress now, and why there is nothing to colour when nobody was in the game. One progress bar instead of two
* Villagers have their model and clothes of their land and profession also without a job, and creatures with an own name have the
  model of their kind. Creatures without a model are listed in the log ("no model for")
* Live game from above: creatures are shown by their faces instead of coloured squares
* Live game from above: chests, barrels and other stores are marked, and the menu of the right button opens them or goes to them in 3D
* Chunks loaded by `/forceload` have a menu: give all of them to a player, or stop loading them. Teams can have all their chunks loaded,
  not loaded or given to somebody else, and a connected area of chunks can be given from the menu of the map
* Tools for claims are a row of icons with the name and explanation of the chosen one
* Menus have no empty lines

## 1.1.2 (2026-12-30)

* Permanently loaded chunks are shown again: the list of the game was not read, so nothing appeared after **Keep loaded**
* **Keep loaded** can be chosen for a player: chunks are claimed for them and counted at their name. When somebody of the team is in
  the game, FTB Chunks loads them too and shows it on the map of the mod
* Live game: a click anywhere opened the menu of the same creature, because its height was taken for its size. That hid the menu of
  places with **Go here in 3D** and teleporting
* The left button only moves maps, menus are opened by the right one (or by a tap)
* **Go here in 3D** is also in the menu of players and creatures, and players can be teleported to a creature

## 1.1.1 (2026-12-30)

* Claims are edited on the map: claim chunks for any player, give them to another one, release them and keep them loaded, by dragging
  over chunks or from the menu of the right button. A team can be released at once and players in the game get extra chunks.
  It uses commands of FTB Chunks and `/forceload` of the game. Claims are shown by default, the live view has a button for them
* Pictures of things are drawn from their real models as in the game: all layers and colours of potions, spawn eggs, buckets with
  liquids, dyed things, things with own shapes. Letters instead of pictures stay only where there is no picture at all
* Maps: both buttons open the menu of the place, **Go here in 3D** walks in at that place, also from the small map during the walk,
  and players and creatures are moved by a click into the map. A click that closes a menu does nothing else
* Operators, the whitelist and bans have their own page **Access** in every instance. A new ban counts for this instance unless all
  are chosen
* The map of a world without any region no longer fails

## 1.1.0 (2026-12-29)

* Operators and the whitelist of the game: page Players, tab Access. A click on a player, in the card or in the menu, makes an
  operator or adds to the whitelist. It works with a running and a stopped instance, levels are set while it is stopped
* Real models of blocks in the 3D walk: stairs, fences, chests, beds, signs, plants and blocks of mods, not only cubes
* Real models of creatures in the 3D walk, those of the game and of mods, with the direction they look and moving legs. They are read
  from programs of the game and mods without running them, and from files of GeckoLib. Things on the ground look like the things
* The power Flying of roles and players does not switch to the creative mode, it gives only the ability to fly (NeoForge, since
  Minecraft 1.21)

## 1.0.9 (2026-12-29)

* Inventory and items in the 3D walk (key E) in the manner of NEI: a bag with clothes, a figure and seven saved inventories, bags and
  ender chests of players, a list of all things of the game and mods with search (`@mod`, `#id`, `$tag`, `-without`, `|`),
  bookmarks, recipes (R) and uses (U) of the game, mods and datapacks. The bag is remembered for every administrator
* The map shows claimed and permanently loaded chunks of all teams on the whole server with their numbers and limits. It reads FTB
  Chunks and FTB Teams, Open Parties and Claims and the loaded chunks of the game itself
* Players in the 3D walk have their real skins, clothes and what they hold in both hands. Your own figure in the game wears what
  you put on in the bag
* The key for all data of what you look at (I) is called NBT editor and is in the hint. A block without NBT data opens an editor of
  its state
* Fixed bosses that appeared and were defeated at once: a boss counts when it is alive for two looks in a row, and an answer of the
  game about somebody else is not taken for it
* An instance that still runs with an older part of MCAdmin beside it says that it needs a restart
* The menu of the browser does not open over windows after a click with the right button in the 3D walk
* When the game refuses parts of the world, the 3D view asks again after three seconds, not all the time

## 1.0.8 (2026-12-29)

* The corner that changes the size of the chat over the live game does not hang alone in the world. It appears together with the
  edges of the chat when the mouse is over its field or somebody writes
* Corners that change the size of the chat, the small map and the search do not take the looks of the top bar of the page

## 1.0.7 (2026-12-29)

* Copying of settings between instances includes rules of the world (gamerules), also those of mods. A running game gets them at
  once, a stopped one right after its next start. Names are translated between versions before and since 1.21.11
* The window Controls can ask for all keys one by one

## 1.0.6 (2026-12-29)

* Keys and buttons of the mouse of the 3D walk can be changed, and there is the sensitivity of the mouse and inverted axes and
  wheel. The server remembers them for every administrator, so they are the same in every browser and on every address
* Fixed players whose names were only numbers. The game mixes answers for commands that come at the same time, and parts of
  identifiers of creatures got into the list of players. Commands now wait for each other. The false players are removed
  from the history when the service starts. Restart the instance after the update

## 1.0.5 (2026-12-29)

* Fixed "The game does not answer: EOF": commands for the remote console are sent one by one, because the game closes the
  connection when two arrive together. It depended on the speed of the machine. Restart the instance after the update

## 1.0.4 (2026-12-29)

* Console, chat and the log fit the window exactly, also with a notice above them, so there are no two scroll bars

## 1.0.3 (2026-12-29)

* The page Updates shows progress of the catalogue of mods, pictures and Java, also when the loading was started by the plan
  or by somebody else. Before, a click only answered that an update is already running
* When CurseForge refuses the key, its own answer is shown and logged. Password managers leave the field of the key alone
* Fields of regular checks are aligned under each other

## 1.0.2 (2026-12-29)

* The web interface can answer to more addresses: `mcadmin alias add NAME`, or a question of the installer. All of them
  share one certificate, and upgrades keep them

## 1.0.1 (2026-12-29)

* Live updates from GitHub: this is the first signed release and it contains the public part of the final release key.
  Version 1.0.0 has another key, so upgrade it once by hand with `./install --upgrade`. Later versions are installed
  from the page Updates

## 1.0.0 (2026-12-29)

* First version. Administration of Minecraft instances with modpacks from CurseForge, Feed the Beast, Modrinth and archives,
  vanilla with snapshots, NeoForge, Forge, Fabric and Quilt
* One instance runs at a time, all of them share one port on IPv4 and IPv6, one can start after a boot
* The right Java for every instance, mods with a check of versions, a catalogue of mods with pictures, an editor of all files
* The live game from above and in 3D with an editor, an editor of data (NBT) with suggestions
* Measuring of every block and creature with colours in the world, reasons and remedies, scan and optimize with a way back
* Players, roles, powers, rules, messages, worlds, map, backups of all instances, signed updates
