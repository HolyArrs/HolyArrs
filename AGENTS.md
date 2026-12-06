# Contributing to HolyArrs with a coding agent

Read the [README](README.md) for the project's scope and the [contribution guide](.github/CONTRIBUTING.md) for its rules. HolyArrs is one self-hosted app for shows, movies and music. It works with the Downloaders and media servers people already run.

## Before changing anything

- Search open and closed issues and pull requests for the same work. Open an issue or comment on the existing one before submitting a patch. Explain what you want to change and why.
- For a small fix or change, you can open a pull request with a link to the issue without waiting for a reply. For a new feature or a big change, agree on the scope with the maintainer in the issue before building it. Keep each pull request to one fix or feature.
- Use the [community forum](https://community.holyarrs.com) for questions and early ideas. Follow the [security policy](.github/SECURITY.md) to report vulnerabilities privately.

## Work within the app's modules

- Use the [architecture guide](docs/dev/architecture.md) and [module rules](docs/dev/modules.md) to find where the change belongs. Use a module's Go service or frontend `index.ts` across module boundaries. Keep SQL in the owning module's store files and route outside calls through `core/outbound`.
- Keep user-facing wording as it is unless wording is the task. Update the relevant user docs when behavior changes.

## Check and submit the work

- Follow [Setup](docs/dev/setup.md) and [Testing](docs/dev/testing.md). Rebuild the embedded web app before running Go checks that serve it. Run the relevant regression tests and the browser project for any page you changed. Use stand-ins for outside services and a separate test config and library.
- Fill in the [pull request template](.github/PULL_REQUEST_TEMPLATE.md). Link the issue, explain the change, and list the commands and manual checks you actually ran. Call out anything you could not verify.
- Have the contributor review the patch and own the submission. A short note about how you used an agent helps reviewers understand how you produced and checked the change. On the first pull request, the contributor should respond to the bot after reading the [CLA](.github/CLA.md). Maintainers review pull requests before merging.
