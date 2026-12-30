# Your first roost

This guide builds a roost from nothing: one family, one machine, the platform tree that models it, a sanitizer rule
file and a scenario. Every value in it is made up. Each step ends with `roost check`, which exits 0 when the roost's data
holds together. [roost.md](../reference/roost.md) lists every key; [glossary.md](../reference/glossary.md) defines the
terms. A line `...` stands for output left out.

The files name their format `roost/v1`. [tyto](https://github.com/sineferro/tyto) is the simulator that serves what a roost
describes.

Build the command first, from the root of a checkout, and put it on your path:

```
go build ./cmd/roost
```

## 1. Make the roost

```
$ roost init site
$ find site | LC_ALL=C sort
site
site/.gitignore
site/families
site/platforms
site/roost.yaml
$ roost check site
roost data sha256:<hex>
not checked: whether a node can be modelled from each start (0), and each operator step against the operator's API (0): tyto roost check does
$ echo $?
0
```

`roost.yaml` marks the directory a roost. The `.gitignore` keeps `captures/raw/` and `captures/sanitized/` out of the
roost's history: if the roost is a git repository, raw captures never enter it.

A check that passes prints two lines. The first is the digest of the roost's own files, which moves with every edit. The
second says what this command cannot check, since it has no simulator to start: tyto's own check does, as the last step
says.

## 2. Write a family

A family is how one controller family answers. It overlays the `dmtf` baseline, which is built in, and adds what the BMC
does that the
baseline does not say. A value that a family states names where it came from in
`from`; `manual` means written by hand, from a manual or from watching the BMC.

A node that models a machine judges writes. The `dmtf` baseline gives an answer for each write the node may refuse, as
`provisional`, and a run's status lists each one it uses; a family gives a write form only where its BMC answers
otherwise. The `roles` name the resources scenarios use by role.

Write `site/families/example.yaml`:

```
$ cat > site/families/example.yaml <<'EOF'
apiVersion: roost/v1
kind: Family
baseline: dmtf
roles:
  system: /redfish/v1/Systems/1
EOF
$ roost check site
...
$ echo $?
0
```

## 3. Write a machine

A machine is the BMC as plain data: each resource it serves, the controller that answers it, and how that controller
writes its head. Values such as `${length}` are filled in as each answer is written. This machine has a service root,
a session collection and one system that can be powered off.

Write `site/machines/unit1.yaml`:

```
$ mkdir -p site/machines
$ cat > site/machines/unit1.yaml <<'EOF'
apiVersion: roost/v1
kind: Machine
family: example
platformId: unit
styles:
  bmc:
    etag: {digits: 20, quoted: true}
    contentType: application/json
    headers:
      - [Content-Type, "${type}"]
      - [Content-Length, "${length}"]
      - [ETag, "${etag}"]
      - [Allow, "${allow}"]
      - [Date, "${date}"]
errors:
  empty: {headers: [[Content-Length, "${length}"], [Date, "${date}"]]}
answers:
  missing: [{under: "", form: empty}]
resources:
  - path: /redfish/v1
    style: bmc
    allow: GET
    build: ServiceRoot
    version: v1_22_0
    body:
      Id: RootService
      Name: Root Service
      Systems: {"@odata.id": /redfish/v1/Systems}
      Links: {Sessions: {"@odata.id": /redfish/v1/SessionService/Sessions}}
  - path: /redfish/v1/SessionService/Sessions
    style: bmc
    allow: GET, POST
    collection: {type: SessionCollection, name: Sessions}
  - path: /redfish/v1/Systems
    style: bmc
    allow: GET
    collection: {type: ComputerSystemCollection, name: Systems, members: [/redfish/v1/Systems/1]}
  - path: /redfish/v1/Systems/1
    style: bmc
    allow: GET
    build: ComputerSystem
    version: v1_29_0
    body:
      Name: System
      PowerState: "On"
      Actions:
        "#ComputerSystem.Reset":
          target: /redfish/v1/Systems/1/Actions/ComputerSystem.Reset
          ResetType@Redfish.AllowableValues: ["On", ForceOff]
EOF
$ roost check site
...
$ echo $?
0
```

The next step gives the machine a platform tree, which models the hardware behind the data, so that its power state
moves when a client resets it.

## 4. Write the platform tree

A platform tree models one kind of machine: its controllers, their levels, the hardware behind them, and a controller
set for each controller at each level. This tree has one controller, the BMC, at one level, `L1`.

Write `site/platforms/unit/topology.yaml`:

```
$ mkdir -p site/platforms/unit
$ cat > site/platforms/unit/topology.yaml <<'EOF'
apiVersion: roost/v1
kind: Topology
controllers:
  bmc: {family: example, exposed: [oob], levels: [L1]}
EOF
```

A bundle names a level for every controller. Write `site/platforms/unit/bundles/b1.yaml`:

```
$ mkdir -p site/platforms/unit/bundles
$ cat > site/platforms/unit/bundles/b1.yaml <<'EOF'
apiVersion: roost/v1
kind: Bundle
controllers: {bmc: L1}
EOF
```

The hardware has one computer, `host`, fed from a port the node does not control. The BMC powers it. Its statechart
says the host has a power region and a boot progress, and which events from above it passes on. Write
`site/platforms/unit/hardware.yaml`:

```
$ cat > site/platforms/unit/hardware.yaml <<'EOF'
apiVersion: roost/v1
kind: Hardware
sku: unit
computers:
  host: {}
power:
  sources: {feed-a: {external: true}}
  graph: {feed-a: []}
wiring:
  bmc: {power: host}
statechart:
  host:
    regions: [power, boot-progress]
    parentEvents: {ac-loss: propagate, ac-restore: propagate, standby: propagate, host-reset: propagate,
      dc-cycle: propagate, ac-cycle: propagate}
EOF
```

The BMC's set at `L1` is one file, `controllers/bmc/L1.yaml`. Its `captures` list names, first, the roost
machine whose capture it is served from. Its `capabilities` switch on the `reset` capability, so that a
`ComputerSystem.Reset` acts on the host. Its
`stated` rows bind the system's `PowerState` to the host's power region, so it shows what the machine does. The family
reads no image name, so the set has no `key`. Write `site/platforms/unit/controllers/bmc/L1.yaml`:

```
$ mkdir -p site/platforms/unit/controllers/bmc
$ cat > site/platforms/unit/controllers/bmc/L1.yaml <<'EOF'
apiVersion: roost/v1
kind: ControllerSet
captures: [{machine: unit1}]
capabilities:
  reset: {}
stated:
  - {at: "/redfish/v1/Systems/1#/PowerState", source: host.power}
EOF
```

The set names `unit1`, but `unit1` does not yet name the tree, so the check refuses the capture:

```
$ roost check site
roost check: platforms/unit lists a capture of a machine or switch that does not hold: controllers/bmc/L1.yaml: /captures/0/machine
$ echo $?
4
```

Add `platform: unit` to the machine:

```
$ echo 'platform: unit' >> site/machines/unit1.yaml
$ roost check site
roost data sha256:<hex>
not checked: whether a node can be modelled from each start (1), and each operator step against the operator's API (0): tyto roost check does
$ echo $?
0
```

The check now loads the tree for its bundle and holds the machine to it. The tree gives the roost its first start: a
machine at a bundle, which a simulator can serve.

## 5. Add a sanitizer rule file

The built-in `base` rules decide what a capture's sanitizer replaces. A roost may add rules for properties its BMCs hold
that `base` does not know, and a family names the files its captures apply. A roost's rule may only `replace`, so it
can only make sanitizing stricter.

Write `site/sanitizer/site.yaml`:

```
$ mkdir -p site/sanitizer
$ cat > site/sanitizer/site.yaml <<'EOF'
apiVersion: roost/v1
kind: SanitizerRules
revision: 1
properties:
  - {property: InventoryLabel, action: replace, class: serial}
EOF
```

Have the family name it:

```
$ echo 'sanitizerRules: [site]' >> site/families/example.yaml
$ roost check site
...
$ echo $?
0
```

A rule that loosens is refused:

```
$ cp site/sanitizer/site.yaml kept.yaml
$ sed 's/action: replace/action: keep/' kept.yaml > site/sanitizer/site.yaml
$ roost check site
roost check: sanitizer rules: file site has a rule with an action that is missing or not allowed
$ echo $?
4
$ mv kept.yaml site/sanitizer/site.yaml
```

## 6. Write a scenario

A scenario is plain-data steps that run on every machine that has what it `needs`. This one powers the system off and
waits for it to show off. `{system}` is the family's role.

Write `site/scenarios/power-off.yaml`:

```
$ mkdir -p site/scenarios
$ cat > site/scenarios/power-off.yaml <<'EOF'
apiVersion: roost/v1
kind: Scenario
needs: [reset]
roles: [system]
steps:
  - session:
      login: admin
      requests:
        - {method: GET, path: "{system}", expect: {at: {/PowerState: "On"}}}
        - {method: POST, path: "{system}/Actions/ComputerSystem.Reset", body: {ResetType: ForceOff},
           expect: {outcome: ok}}
  - wait: {request: {method: GET, path: "{system}"}, expect: {at: {/PowerState: "Off"}}, polls: 60, every: 1s}
EOF
$ roost check site
...
$ echo $?
0
```

`roost check` holds the scenario to its form and to the roost. It runs nothing.

## 7. Serve it

The roost now describes a node that [tyto](https://github.com/sineferro/tyto) can serve. `tyto roost check site` makes this
check again, and then starts each machine as `tyto serve` would, so that it finds what only a start shows. tyto's guides go
on from here: [serve a node](https://github.com/sineferro/tyto/blob/main/docs/guides/serve.md),
[write a scenario](https://github.com/sineferro/tyto/blob/main/docs/guides/scenarios.md) and
[run a roost's scenarios](https://github.com/sineferro/tyto/blob/main/docs/guides/run-scenarios.md).

## Where next

- [roost.md](../reference/roost.md) lists every key of every file, and what a check refuses.
- [capabilities.md](../reference/capabilities.md) lists the capabilities a set can switch on.
- [capture.md](capture.md) records a real BMC into the roost, to model it on a platform tree in place of a hand-written
  machine. [characterize.md](characterize.md) says how the pieces follow from a capture.
- The test roost, `testing/roost/`, holds larger shapes: a BMC relaying a second controller (`relay`), firmware levels
  across two bundles (`levels`), staged BIOS settings (`stage`) and virtual media (`media`).
