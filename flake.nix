{
  description = "Development shell for this repository's container image builds";

  inputs = {
    # Unstable: the release channels lag behind .mise/config.toml's min_version. flake.lock pins it.
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
  };

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          # Only mise, so the tools stay the ones mise.lock pins and CI installs. Taking them from
          # nixpkgs too would be a second set of versions that drifts from the one CI runs.
          packages = [ pkgs.mise ];

          shellHook = ''
            echo "mise ready; run: mise install --locked" >&2
          '';
        };
      });
    };
}
