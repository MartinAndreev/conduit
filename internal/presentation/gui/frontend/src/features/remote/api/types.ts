export type RemoteTransportMode = 'tailscale0' | 'tsnet' | 'loopback_test';

export interface RemoteConfigDTO {
  enabled: boolean;
  transport: RemoteTransportMode;
  port: number;
  hostname?: string;
  enable_https?: boolean;
  require_device_token: boolean;
  allowed_tailscale_users?: string[];
}

export interface TailscaleInfoDTO {
  available: boolean;
  ipv4?: string;
  ipv6?: string;
  dns_name?: string;
  login_name?: string;
  backend_state?: string;
}

export interface RemoteDeviceSessionDTO {
  id: string;
  label: string;
  token_preview?: string;
  tailscale_user?: string;
  remote_addr?: string;
  created_at: string;
  last_seen_at: string;
  revoked: boolean;
}

export interface MachineDescriptorDTO {
  machine_id: string;
  instance_id: string;
  name: string;
  endpoint?: string;
  transport?: RemoteTransportMode;
  online: boolean;
  self: boolean;
}

export interface RemoteStatusDTO {
  config: RemoteConfigDTO;
  running: boolean;
  listen_addr?: string;
  access_url?: string;
  https_url?: string;
  https_warning?: string;
  tailscale: TailscaleInfoDTO;
  active_sessions: RemoteDeviceSessionDTO[];
  warning?: string;
  machines: MachineDescriptorDTO[];
}

export interface IssuedRemoteTokenDTO {
  session: RemoteDeviceSessionDTO;
  token: string;
  pairing_url?: string;
}

export interface UpdateRemoteConfigInput {
  enabled?: boolean;
  transport?: RemoteTransportMode;
  port?: number;
  hostname?: string;
  enable_https?: boolean;
  require_device_token?: boolean;
  allowed_tailscale_users?: string[];
}
