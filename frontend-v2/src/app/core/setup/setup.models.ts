export interface ModuleFlags {
  socEnabled: boolean;
  nocEnabled: boolean;
}

/** GET /api/setup/status */
export interface SetupStatus extends ModuleFlags {
  setupCompleted: boolean;
  /** Se purgó la base: el asistente pide el código que se mostró al purgar. */
  codeRequired?: boolean;
}

/** POST /api/setup/bootstrap */
export interface BootstrapRequest extends ModuleFlags {
  adminUsername: string;
  adminEmail: string;
  adminPassword: string;
  /** Enciende la Ticketera; sola (sin SOC ni NOC) = "solo Ticketera". */
  ticketsEnabled?: boolean;
  setupCode?: string;
}
