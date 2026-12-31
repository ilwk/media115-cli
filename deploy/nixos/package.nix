{ lib, buildGoModule }:

buildGoModule {
  pname = "strm-go";
  version = "unstable";
  src = lib.fileset.toSource {
    root = ../..;
    fileset = lib.fileset.unions [
      ../../go.mod
      ../../cmd
      ../../internal
      ../../third-party
    ];
  };

  vendorHash = null;
  subPackages = [ "cmd/strm" ];
  env.CGO_ENABLED = 0;
  ldflags = [ "-s" "-w" ];

  postInstall = ''
    mkdir -p "$out/share/doc/strm-go"
    cp -r third-party "$out/share/doc/strm-go/"
  '';

  meta = {
    description = "Lightweight cloud media management CLI";
    mainProgram = "strm";
  };
}
