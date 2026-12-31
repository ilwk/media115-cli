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

    web = {
      enable = lib.mkEnableOption "authenticated search and share transfer UI";
      libraryDirectory = lib.mkOption {
        type = lib.types.str;
        default = "";
        description = "Existing writable media-library directory for Web imports (outside the Nix store).";
      };
      group = lib.mkOption {
        type = lib.types.str;
        default = "strm-go";
        description = "Existing media group for the stable Web service account, or the default strm-go group.";
      };
    };

    environmentFile = lib.mkOption {
      type = lib.types.str;
      default = "/etc/strm/serve.env";
      description = "Absolute runtime path to a root-readable file containing credentials and the signing secret. Keep the file outside the Nix store.";
    };
  };

  config = lib.mkIf cfg.enable {
    assertions = [
      {
        assertion = lib.hasPrefix "/" cfg.environmentFile
          && !(lib.hasPrefix "/nix/store/" cfg.environmentFile);
        message = "services.strm-go.environmentFile must be an absolute path outside the Nix store.";
      }
      {
        assertion = !cfg.web.enable || (lib.hasPrefix "/" cfg.web.libraryDirectory
          && cfg.web.libraryDirectory != "/" && !(lib.hasPrefix "/nix/store/" cfg.web.libraryDirectory));
        message = "services.strm-go.web.libraryDirectory must be an absolute, non-root writable library directory.";
      }
    ];

    environment.systemPackages = [ cfg.package ];

    users.groups.strm-go = lib.mkIf (cfg.web.enable && cfg.web.group == "strm-go") { };
    users.users.strm-go = lib.mkIf cfg.web.enable {
      isSystemUser = true;
      group = cfg.web.group;
    };

    systemd.services.strm = {
      description = "strm-go playback redirect service";
      after = [ "network.target" ];
      wantedBy = [ "multi-user.target" ];

      environment = lib.mkIf cfg.web.enable {
        STRM_GO_LIBRARY_DIR = cfg.web.libraryDirectory;
      };

      serviceConfig = {
        Type = "exec";
        ExecStart = utils.escapeSystemdExecArgs ([
          (lib.getExe' cfg.package "strm")
          "serve"
          "--listen"
          cfg.listen
        ] ++ lib.optional cfg.web.enable "--web");
        EnvironmentFile = cfg.environmentFile;
        Restart = "on-failure";
        RestartSec = "3s";
        DynamicUser = !cfg.web.enable;
        User = lib.mkIf cfg.web.enable "strm-go";
        Group = lib.mkIf cfg.web.enable cfg.web.group;
        ReadWritePaths = lib.mkIf cfg.web.enable [ cfg.web.libraryDirectory ];
        NoNewPrivileges = true;
        PrivateTmp = true;
        ProtectSystem = "strict";
        ProtectHome = true;
      };
    };
  };
}
