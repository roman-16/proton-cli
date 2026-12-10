{
  description = "Unofficial, end-to-end encrypted CLI for Proton Mail, Drive, Calendar, Pass, Meet and Contacts";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    { self, nixpkgs }:
    let
      release = nixpkgs.lib.importJSON ./flake.release.json;
      archives = {
        aarch64-darwin = "darwin_arm64";
        aarch64-linux = "linux_arm64";
        x86_64-darwin = "darwin_amd64";
        x86_64-linux = "linux_amd64";
      };
      forAllSystems =
        f: nixpkgs.lib.genAttrs (builtins.attrNames archives) (system: f nixpkgs.legacyPackages.${system});
    in
    {
      packages = forAllSystems (
        pkgs:
        let
          archive = archives.${pkgs.stdenv.hostPlatform.system};
        in
        {
          default = pkgs.stdenvNoCC.mkDerivation {
            pname = "proton-cli";
            inherit (release) version;

            src = pkgs.fetchurl {
              url = "https://github.com/roman-16/proton-cli/releases/download/v${release.version}/proton-cli_${release.version}_${archive}.tar.gz";
              sha256 = release.sha256.${archive};
            };

            sourceRoot = ".";

            nativeBuildInputs = [ pkgs.installShellFiles ];

            installPhase = ''
              runHook preInstall
              install -D --mode=755 proton $out/bin/proton
              ln -s proton $out/bin/proton-cli
              installShellCompletion --cmd proton \
                --bash completions/proton.bash \
                --fish completions/proton.fish \
                --zsh completions/proton.zsh
              installShellCompletion --cmd proton-cli \
                --bash completions/proton.bash \
                --fish completions/proton-cli.fish
              runHook postInstall
            '';

            dontPatchELF = true;
            dontStrip = true;

            doInstallCheck = true;
            nativeInstallCheckInputs = [ pkgs.versionCheckHook ];

            meta = {
              description = "Unofficial, end-to-end encrypted CLI for Proton Mail, Drive, Calendar, Pass, Meet and Contacts";
              homepage = "https://github.com/roman-16/proton-cli";
              license = pkgs.lib.licenses.mit;
              mainProgram = "proton";
              platforms = builtins.attrNames archives;
              sourceProvenance = [ pkgs.lib.sourceTypes.binaryNativeCode ];
            };
          };
        }
      );

      apps = forAllSystems (pkgs: {
        default = {
          type = "app";
          program = "${self.packages.${pkgs.stdenv.hostPlatform.system}.default}/bin/proton";
          meta.description = "Unofficial CLI for Proton Mail, Drive, Calendar, Pass, Meet and Contacts";
        };
      });

      formatter = forAllSystems (pkgs: pkgs.nixfmt);
    };
}
