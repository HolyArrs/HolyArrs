# How HolyArrs is run

## Who decides

HolyArrs is maintained by Luis ([@CoderLuii](https://github.com/CoderLuii)). He is the lead maintainer and makes the final call on what goes in, what ships and when.

Anyone can propose a change. Ideas and votes go to the [roadmap](https://holyarrs.com/roadmap/) and the [HolyArrs Community](https://community.holyarrs.com). Bugs and requests go to [GitHub issues](https://github.com/HolyArrs/HolyArrs/issues). Code goes in as a pull request, as described in [CONTRIBUTING.md](CONTRIBUTING.md).

The roadmap is ordered by votes. When the maintainer turns an idea down, he says why on its issue or thread.

## Roles

| Role | Who | What they do |
| --- | --- | --- |
| Lead maintainer | @CoderLuii | Reviews and merges pull requests, cuts releases, signs builds, handles security reports, owns the org, the Docker Hub image and the holyarrs.com domain. |
| Contributor | Anyone with a merged pull request | Sends fixes and features, answers in issues, tests release candidates. Must sign the [CLA](CLA.md) once. |
| Reporter | Anyone | Opens issues and security reports. Credited in the release notes. |

A contributor who keeps sending good work can be asked to become a maintainer with write access. New maintainers are added to [CODEOWNERS](CODEOWNERS) and listed here.

## How changes get in

- Every change lands through a pull request. `main` is protected: no force pushes, no deletes, and these checks must pass first: the image build and scan, the arm builds, CodeQL and the CLA.
- Work is split into small pull requests, usually one fix or one feature each, so each one can be read in one sitting. Fixes for a release go into `release/<version>` first, then merge back into `main`.
- A review checks that the change does what its issue asks, comes with tests, keeps existing behaviour and settings working, adds no new outside calls or secrets, and passes CI. What a good pull request looks like is in [docs/dev/contributing.md](../docs/dev/contributing.md#what-a-good-pull-request-looks-like).

## Access continuity

If the lead maintainer can't carry on, the project can still be kept alive:

- The code, issues, releases and history live on GitHub and are open to everyone under the AGPL-3.0, so anyone can fork and continue.
- LUIS-TO-CONFIRM: where org owner access, the Docker Hub account, the holyarrs.com domain and the signing keys are kept, and who can hand them over (and how fast) if the maintainer can't.
- Release signing uses GitHub's keyless build attestations, so a new maintainer with org access can sign builds right away.

## Bus factor

Today one person can merge and release. We are working to add a second maintainer from the regular contributors so that the project does not depend on one person.
