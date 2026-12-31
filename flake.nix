{
  description = "strm-go NixOS module";

  outputs = { self }: {
    nixosModules.default = import ./deploy/nixos/module.nix;
  };
}
