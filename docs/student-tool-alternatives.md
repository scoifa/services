# Compare existing tools for common student tasks

Source documentation checked December 18, 2026 in India. The two options
per task describe documented behavior. The proposed starting paths and
observations are hypotheses for future learner checks.

## Publish and hand over a society page

**Outcome** Two editors can update and recover one public page.

- **GitHub Pages.** A free public repository can serve HTML, CSS and
  JavaScript. Repository owners manage access and can recover an earlier
  revision from Git history. A group needs accounts and an owner who will
  hand over access. [GitHub Pages documentation](https://docs.github.com/en/pages/getting-started-with-github-pages/what-is-github-pages)
- **GitLab Pages.** The free tier serves static files from a GitLab project
  through its CI/CD pipeline. An editor needs project access and a working
  deployment configuration. The one-file source can be downloaded from
  either provider. [GitLab Pages documentation](https://docs.gitlab.com/user/project/pages/)

Start with the [SCOIFA publishing guide](https://scoifa.github.io/website/publish/)
or a tool the society already maintains. Observe a successor publish a
sample update and restore a prior version from the written instructions.
A repeated inability to hand over publishing rights could justify a
separately approved workflow experiment.

## Learn Linux and check a local service

**Outcome** A learner can run shell commands and verify a local HTTP response.

- **Existing Linux terminal or WSL.** Use the [loopback lab](https://github.com/scoifa/infra/blob/main/docs/first-lab.md)
  with an existing terminal. Microsoft's standard initial WSL installation
  requires a supported Windows version, administrator access and a restart.
  Keep exercise files in a learner-owned folder for reuse.
  [Microsoft WSL installation guide](https://learn.microsoft.com/en-us/windows/wsl/install)
- **SCOIFA NixOS VM.** The pinned lab runs a disposable VM on x86-64 Linux
  or WSL2 and requires a working Nix setup and network access for the
  initial build or download. It provides an isolated guest for service
  recovery. Keep reusable work in source files outside the disposable
  exercise. [SCOIFA VM lab](https://github.com/scoifa/infra/blob/main/docs/nixos-lab.md)

Start with the already available terminal. Observe whether a learner on
a managed computer can complete the loopback check with their ordinary
account. Repeatable access or hardware blockers could justify an approved
facilitated lab using existing machines.

## Run and keep a small notebook

**Outcome** A learner can run a notebook on invented data and reopen their work.

- **JupyterLite.** An existing deployment runs a notebook inside the browser.
  Available packages depend on the browser kernel. Browser storage is
  tied to that deployment and browser, so download the notebook and any
  data files needed to rerun it. [JupyterLite usage guide](https://jupyterlite.readthedocs.io/en/stable/quickstart/using.html)
- **Local JupyterLab.** Install it in a learner-controlled Python environment.
  The notebook and data are ordinary files. Reproduction still needs the
  corresponding interpreter and libraries. [JupyterLab installation guide](https://jupyterlab.readthedocs.io/en/stable/getting_started/installation.html)

Start with JupyterLite for a supported sample or a local environment already
provided by a course. Observe whether the chosen browser kernel can run the
required imports and whether the downloaded copy reruns on another supported
setup. A repeated dependency or compute gap on available equipment would
justify reviewing a narrow experiment against the [pilot checklist](pilot-readiness.md).
