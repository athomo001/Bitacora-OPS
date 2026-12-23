import { inject } from '@angular/core';
import { CanActivateFn, Router } from '@angular/router';
import { PermissionsService } from './permissions.service';

/**
 * La Bitácora es del perfil Operativo de SOC/NOC, del admin y del auditor:
 * la misma regla que RequireOperational en el backend, que es quien manda.
 * Los departamentos no comparten información (decisión del dueño
 * 2026-12-23): quien no es Operativo (TI, CSM…) va a la Ticketera, que sí es
 * compartida.
 */
export const operationalGuard: CanActivateFn = async () => {
  const perms = inject(PermissionsService);
  const router = inject(Router);
  await perms.load();
  return perms.operational() || perms.user()?.role === 'auditor' || router.parseUrl('/tickets');
};
