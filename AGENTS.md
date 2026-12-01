# Agent notes (mbartsch fork)

## Dev deploy to fondor

- Host: `fondor` (`fondor.bartsch.red`), reached with `ssh fondor`. It runs the container `holyarrs` from the image `holyarrs:dev`.
- Build: every build gets a version: the newest official release with 1 added to its last number, plus the short git commit id. Builds between releases keep the same number and differ by commit id: with `1.3.15` the newest release, every build is `1.3.16-<commit>`; once `1.3.16` is released, builds become `1.3.17-<commit>`. Fetch upstream tags first so a new release is seen. Build from the repo root (`make docker` does not pass a version):

  ```sh
  git fetch -q upstream --tags
  base=$(git tag -l '[0-9]*' --sort=-v:refname | head -1)
  version="${base%.*}.$(( ${base##*.} + 1 ))-$(git rev-parse --short HEAD)"
  docker build -f deploy/Dockerfile --build-arg VERSION="$version" -t holyarrs:dev .
  ```

  Example: `1.3.15` becomes `1.3.16-8bc25874`. The `-<commit>` suffix keeps it plain semver, which the plugin version checks require. The build uses the working tree, so uncommitted changes go in too, and the commit id does not show them.
- Copy: keep the running image under a backup tag, then load the new one:

  ```sh
  ssh fondor "docker tag holyarrs:dev holyarrs:before-<what>-$(date +%s)"
  docker save holyarrs:dev | ssh fondor docker load
  ```

- Loading does not restart anything. The container takes the new image only when it is recreated on fondor.
- A newer image migrates the database on first start. The old image then refuses that data, so rolling back needs the database backup the update made.
