{ config, lib, pkgs, utils, ... }:

let
  cfg = config.services.strm-go;
in
{
  options.services.strm-go = {
    enable = lib.mkEnableOption "strm-go playback redirect service";

    package = lib.mkOption {
      type = lib.types.package;
      default = pkgs.callPackage ./package.nix { };
      defaultText = lib.literalExpression "pkgs.callPackage ./package.nix { }";
      description = "Package providing the strm executable.";
    };

    listen = lib.mkOption {
      type = lib.types.str;
      default = "127.0.0.1:8091";
      description = "HTTP listen address for the playback service.";
    };

    environmentFile = lib.mkOption {
      type = lib.types.str;
      default = "/etc/strm/serve.env";
      description = "Absolute runtime path to a root-readable file containing the token and signing secret. Keep the file outside the Nix store.";
    };
  };

  config = lib.mkIf cfg.enable {
    assertions = [
      {
        assertion = lib.hasPrefix "/" cfg.environmentFile
          && !(lib.hasPrefix "/nix/store/" cfg.environmentFile);
        message = "services.strm-go.environmentFile must be an absolute path outside the Nix store.";
      }
    ];

    environment.systemPackages = [ cfg.package ];

    systemd.services.strm = {
      description = "strm-go playback redirect service";
      after = [ "network.target" ];
      wantedBy = [ "multi-user.target" ];

      serviceConfig = {
        Type = "exec";
        ExecStart = utils.escapeSystemdExecArgs [
          (lib.getExe' cfg.package "strm")
          "serve"
          "--listen"
          cfg.listen
        ];
        EnvironmentFile = cfg.environmentFile;
        Restart = "on-failure";
        RestartSec = "3s";
        DynamicUser = true;
        NoNewPrivileges = true;
        PrivateTmp = true;
        ProtectSystem = "strict";
        ProtectHome = true;
      };
    };
  };
}
