# File and Directory Map

This guide maps where Oracle Database files, logs, diagnostic traces, Data Pump dumps, and generated reports (HTML/text snapshots like AWR and ADDM) are located in **standard Oracle 19c** compared to **OraLab (Docker)**, and how users can access them on their host machine.

---

## 1. Quick Location Reference

| Category | Typical Files | Standard Oracle 19c (Native Host) | OraLab (Inside Container) | Where on Host / How to Access |
| :--- | :--- | :--- | :--- | :--- |
| **Performance Reports & Snapshots** | AWR (`awrrpt_*.html`), ADDM (`addmrpt_*.txt`), ASH (`ashrpt_*.html`), SQL Monitor (`sqlmon_*.html`) | Current working directory where `sqlplus` was launched | `/home/oracle/` (container working directory) | Extract with `docker compose cp` or spool directly |
| **Database Logs** | `alert_ORCLCDB.log`, listener logs (`listener.log`) | `$ORACLE_BASE/diag/rdbms/<sid>/<SID>/trace/` | `/opt/oracle/diag/rdbms/orclcdb/ORCLCDB/trace/alert_ORCLCDB.log` | Run `oralab logs` or inspect via ADRCI |
| **Session Traces** | `<SID>_ora_<PID>.trc`, `.trm` (from `10046`, `10053`, optimizer dumps) | `$ORACLE_BASE/diag/rdbms/<sid>/<SID>/trace/` | `/opt/oracle/diag/rdbms/orclcdb/ORCLCDB/trace/` | Extract with `docker compose cp` or view with ADRCI |
| **Incident Dumps** | `incdir_<ID>/` (from `ORA-00600`, `ORA-07445`) | `$ORACLE_BASE/diag/rdbms/<sid>/<SID>/incident/` | `/opt/oracle/diag/rdbms/orclcdb/ORCLCDB/incident/` | Managed via `oralab exec -- adrci` |
| **Data Pump** | `*.dmp`, `*.log` (from `expdp` / `impdp`) | `$ORACLE_BASE/admin/<sid>/dpdump/` (the `DATA_PUMP_DIR` directory object) | `/opt/oracle/admin/ORCLCDB/dpdump/` | Extract or copy dump files using `docker compose cp` |
| **Datafiles & Tablespaces** | `SYSTEM01.DBF`, `SYSAUX01.DBF`, `UNDOTBS01.DBF`, `USERS01.DBF`, redo logs, control files | Set during DBCA or in `db_create_file_dest` | `/opt/oracle/oradata/` | Stored in Docker named volume `oralab-oradata` |

---

## 2. Details by File Category

### A. Performance Reports & Snapshots (AWR / ADDM / ASH)

When running Oracle diagnostic snapshot scripts inside SQL*Plus:
* **AWR Report:** `@?/rdbms/admin/awrrpt.sql`
* **ADDM Report:** `@?/rdbms/admin/addmrpt.sql`
* **ASH Report:** `@?/rdbms/admin/ashrpt.sql`

Oracle prompts for report type (`html` or `text`) and a report name. 
* By default, Oracle writes this file to its **current working directory**: `/home/oracle/<report_name>.html`.
* **Copying to host:** From your lab directory, extract the generated file to your local computer:
  ```powershell
  docker compose cp oracle:/home/oracle/awrrpt_1_20.html .\awrrpt_1_20.html
  ```
* **Direct spooling to host:** You can also run SQL*Plus non-interactively and redirect standard output directly to a file on your machine:
  ```powershell
  oralab sqlplus -s / as sysdba @generate_report.sql > .\my_report.html
  ```

---

### B. Logs and Trace Files (ADR - Automatic Diagnostic Repository)

Oracle 19c organizes all operational logs and session traces under the **Automatic Diagnostic Repository (ADR)**.
The root is `/opt/oracle/diag/rdbms/orclcdb/ORCLCDB/`.

1. **Alert Log (`alert_ORCLCDB.log`):**
   * Located at: `/opt/oracle/diag/rdbms/orclcdb/ORCLCDB/trace/alert_ORCLCDB.log`.
   * OraLab provides a shortcut to view the latest lines without hunting for the file:
     ```console
     oralab logs
     oralab logs --follow
     ```
2. **Session Traces (`.trc`):**
   * Generated whenever SQL trace or optimizer trace is enabled (`ALTER SESSION SET SQL_TRACE=TRUE;`).
   * Located in `/opt/oracle/diag/rdbms/orclcdb/ORCLCDB/trace/`.
   * You can query the exact trace filename for your current session in SQL*Plus:
     ```sql
     SELECT value FROM v$diag_info WHERE name = 'Default Trace File';
     ```

---

### C. Data Pump (`DATA_PUMP_DIR`)

When using `expdp` or `impdp`, Oracle does not write to arbitrary filesystem paths; it writes to a database directory object named `DATA_PUMP_DIR`.

* **Path in container:** `/opt/oracle/admin/ORCLCDB/dpdump/`
* **Verify in SQL\*Plus:**
  ```sql
  SELECT directory_name, directory_path FROM dba_directories WHERE directory_name = 'DATA_PUMP_DIR';
  ```
* **Copy a `.dmp` file to your host:**
  ```powershell
  docker compose cp oracle:/opt/oracle/admin/ORCLCDB/dpdump/export.dmp .\export.dmp
  ```
* **Copy a `.dmp` file from your host into Oracle:**
  ```powershell
  docker compose cp .\import.dmp oracle:/opt/oracle/admin/ORCLCDB/dpdump/import.dmp
  ```

---

### D. Core Database Files (Datafiles, Redo Logs, Control Files)

* **Location:** `/opt/oracle/oradata/` (and subdirectories for PDBs: `/opt/oracle/oradata/ORCLCDB/ORCLPDB1/`).
* **Persistence:** This directory is mapped to the external Docker volume `oralab-oradata`.
* Even if the container is stopped or recreated, this data persists safely on the Docker storage volume.

---

## 3. Querying Paths Inside Oracle

You can always check where Oracle thinks all its diagnostic files and directories live by querying `v$diag_info`:

```sql
oralab sqlplus / as sysdba
```

```sql
SELECT name, value FROM v$diag_info;
```

This returns the exact paths on disk for:
* `Diag Trace` (alert log and session traces)
* `Diag Incident` (incident dumps)
* `ADR Home` (root of diagnostic tree)
* `Default Trace File` (active session trace file)

