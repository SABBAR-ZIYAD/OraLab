# OraLab

OraLab is a small, local development wrapper around Docker Compose and Oracle Database. It runs the unmodified official Oracle Database 19c Enterprise image, keeps database files in the external Docker volume `oralab-oradata`, publishes Oracle only on loopback, and exposes the image's native tools through short commands. Docker Compose is the lifecycle source of truth; OraLab never rebuilds Oracle and never deletes database data.

OraLab manages **one Oracle database per computer user**. Its canonical configuration is stored in `%USERPROFILE%\.oralab` on Windows or `~/.oralab` on Linux and macOS, while the database files remain in the single Docker volume `oralab-oradata`. Commands can therefore be run from any directory; separate folders do not create separate databases.

## Quick start for Windows

This walkthrough installs OraLab globally in one command and ends at a working SQL*Plus prompt. Once installed, you can run `oralab` commands from **any** Command Prompt (`cmd`) or PowerShell directory.

### 1. Install the prerequisite

Before continuing, install:

- [Docker Desktop](https://www.docker.com/products/docker-desktop/)

Start Docker Desktop and wait until it says the engine is running. Docker must have at least 6 GiB of memory available. You should also have at least 20 GiB of free disk space; 30 GiB is recommended.

OraLab and the Oracle image require a 64-bit Intel or AMD computer. ARM computers are not part of this beginner setup. You do **not** need Git to install or use OraLab.

### 2. Prepare your Oracle account once

1. Sign in to the [Oracle Container Registry](https://container-registry.oracle.com/).
2. Open **Database**, then **enterprise**.
3. Read and accept Oracle's license terms.

OraLab does not distribute Oracle Database. The official image is downloaded directly from Oracle after you accept its terms.

### 3. Install OraLab globally

Open PowerShell and run:

```powershell
irm https://raw.githubusercontent.com/SABBAR-ZIYAD/OraLab/main/install.ps1 | iex
```

This downloads the latest verified OraLab release, installs `oralab.exe`, and adds it to your Windows `PATH` so it works from any Command Prompt (`cmd`) or PowerShell window.
At the end, the installer prints the complete first-run checklist: accept Oracle's registry terms, run `docker login`, start the database, and open SQL*Plus.

Verify the installation (open a new `cmd` or PowerShell window if needed):

```powershell
oralab version
```

### 4. Sign Docker in to Oracle

```powershell
docker login container-registry.oracle.com
```

Enter your Oracle Container Registry username and password when Docker asks. Docker stores this login, so you normally do this only once. If you have already logged in successfully, you can skip this step.

### 5. Start Oracle Database (from anywhere)

Make sure Docker Desktop is running, open Command Prompt (`cmd`) or PowerShell anywhere, and run:

```powershell
oralab up
```

*(You can also run `oralab start`.)*

On your first run, OraLab automatically initializes its global workspace in `%USERPROFILE%\.oralab` and asks you to create and confirm an Oracle database password. Nothing appears while you type the password; this is normal and keeps it private. Use at least eight characters with an uppercase letter, a lowercase letter, and a number.

> **Optional:** To customize CPU or memory limits before starting, run `oralab init --cpus 4 --memory 8g` from any directory. It always configures the same global workspace unless the legacy `--project-dir` compatibility option is explicitly supplied.

If you used an older OraLab version with `.env`, `.env.example`, and `compose.yaml` in a project folder, run any OraLab command once from that folder. OraLab safely copies those configuration files to the global workspace and leaves the originals unchanged as a backup. It continues using the same database volume; it does not create or copy database data.

The first `oralab up` downloads the large Oracle image and creates the database, so it can take 10–30 minutes depending on the computer and internet connection. Leave the terminal window open. OraLab reports progress and returns when Oracle is ready.

To watch the full Oracle startup log, open a second `cmd` or PowerShell window and run:

```powershell
oralab logs --follow
```

Press `Ctrl+C` to stop watching the log; this does not stop Oracle.

### 6. Open SQL*Plus

Check the database and open its SQL shell from any directory:

```powershell
oralab status
oralab shell
```

When you see a prompt similar to `SQL>`, SQL*Plus is working. Try these commands:

```sql
SHOW PDBS;
ALTER SESSION SET CONTAINER = ORCLPDB1;
SELECT SYSDATE FROM DUAL;
EXIT;
```

`ORCLPDB1` is the default pluggable database where you normally create lab users and schemas. `EXIT` returns to your terminal.

### 7. Stop and restart later

Stop Oracle safely from any directory without deleting your database:

```powershell
oralab stop
```

Start it again later from any directory:

```powershell
oralab up
```

Your database files remain in the Docker volume named `oralab-oradata`.

### 8. Update OraLab

Whenever a new version of OraLab is published on GitHub, update it from any `cmd` or PowerShell window by running:

```powershell
oralab update
```

If an update is available, OraLab downloads, verifies, and replaces itself automatically. If you are already on the latest version, it reports that there is nothing to update.

## If setup does not finish

### `cmd` or PowerShell says `oralab` is not recognized

Close your terminal and open a new `cmd` or PowerShell window so it loads the updated `PATH`, then run `oralab version` again.

### `oralab init` or `oralab up` reports `context deadline exceeded`

Docker Desktop did not answer in time. Make sure Docker Desktop is fully running, then run `oralab up` again. OraLab will not overwrite a completed configuration.

### OraLab says the managed volume already exists but its configuration is missing

An older OraLab workspace already owns the database volume. Return to the folder containing its `.env`, `.env.example`, and `compose.yaml`, then run `oralab status` once. OraLab copies that configuration to the global workspace without changing the original files or database data. Then commands work from any directory.

### The image download is denied

Return to the Oracle Container Registry, confirm that you accepted the **Database Enterprise** terms, then run:

```powershell
docker login container-registry.oracle.com
oralab up
```

For additional help, run `oralab doctor` and see [Troubleshooting](docs/troubleshooting.md).

## Linux and macOS installation

The same global workflow applies on supported Intel/AMD 64-bit systems. Install OraLab globally with:

```sh
curl -fsSL https://raw.githubusercontent.com/SABBAR-ZIYAD/OraLab/main/install.sh | bash
```

Open a new terminal and continue from any directory with `oralab version`, `docker login container-registry.oracle.com`, `oralab up`, and `oralab shell` (using `~/.oralab` as the global workspace).

## Everyday use

```console
oralab up                         Start the lab and wait for Oracle readiness
oralab status                     Show the selected image and Oracle state
oralab shell                      Open SQL*Plus as local OS-authenticated SYSDBA
oralab stop                       Gracefully stop Oracle and preserve all data
oralab logs                       Show the latest 200 Oracle log lines
oralab logs --follow              Follow Oracle logs until Ctrl+C
oralab doctor                     Diagnose the local configuration
oralab update                     Update OraLab to the latest release
oralab ui                         Open the localhost manager
```

Native Oracle utilities are passed directly to the running Compose service named `oracle`:

```console
oralab sqlplus / as sysdba
oralab rman target /
oralab lsnrctl status
oralab expdp ...
oralab impdp ...
oralab exec dbca -help
```

OraLab preserves each argument and the native command's exit status. It does not interpret SQL, mount arbitrary host files, or start a second Oracle container for a utility command.

## Manager UI

Run `oralab ui` to open the localhost Manager. It presents the host, Docker, Oracle container, and database state together with safe lifecycle controls.

![OraLab Manager environment and Oracle lifecycle controls](docs/1.png)

The resource view shows the configured CPU and memory limits, current container usage, and persistent Oracle data mount.

![OraLab Manager resource limits and current usage](docs/2.png)

## Connections and interfaces

- Oracle listener: `127.0.0.1:1521`
- Default SID: `ORCLCDB`
- Default PDB/service: `ORCLPDB1`
- OraLab Manager: `http://127.0.0.1:8765`
- Oracle EM Express candidate URL: `https://127.0.0.1:5500/em/`

Port 5500 is mapped locally, but EM Express availability depends on the selected Oracle image and database-side configuration. OraLab reports it as a feature to verify rather than changing the database automatically. A local HTTPS certificate warning is normal when EM Express uses its self-signed certificate.

## Advanced image customization

The default image is:

```text
container-registry.oracle.com/database/enterprise:19.3.0.0
```

Technical users may change only the `image:` value under the `oracle` service in `compose.yaml`. That file is the source of truth and OraLab does not rewrite it during `up`, `stop`, `status`, `doctor`, utility execution, or UI use. All commands continue to target the Compose service named `oracle`.

Image substitution is best-effort and is not an automatic database upgrade. You are responsible for selecting an official image compatible with the environment variables, tools, health behavior, architecture, and existing database files. After a successful new-lab start—or during a guarded V1 handover—OraLab records the selected image in `.oralab-state`; changing it while reusing an existing data volume is refused. Back up and migrate the database using Oracle-supported procedures or use a separately prepared empty volume—OraLab never upgrades, overwrites, or deletes database files.

## Safety boundaries

- `oralab stop` uses Compose stop; it does not run `down -v`.
- The external volume `oralab-oradata` is never deleted by OraLab.
- Listener, EM Express, and Manager ports bind to `127.0.0.1` only.
- OraLab refuses automatic takeover when it detects the legacy `oralab-oracle` container.
- The Manager has no generic shell or SQL endpoint and never receives an unrestricted Docker socket.
- Oracle Database is proprietary software governed by Oracle's separate license and registry terms. OraLab does not redistribute Oracle software.

## More documentation

- [Command reference](docs/commands.md)
- [File and directory map](docs/storage-map.md)
- [Architecture and security](docs/architecture.md)
- [Compose lifecycle decision](docs/adr-0001-compose-lifecycle.md)
- [Safe migration from V1](docs/migration.md)
- [Troubleshooting](docs/troubleshooting.md)
- [Verification](docs/verification.md)
