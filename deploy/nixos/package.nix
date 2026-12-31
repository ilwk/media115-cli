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
    ];
  };

  vendorHash = null;
  subPackages = [ "cmd/strm" ];
  env.CGO_ENABLED = 0;
  ldflags = [ "-s" "-w" ];

  meta = {
    description = "Lightweight cloud media management CLI";
    mainProgram = "strm";
  };
}
