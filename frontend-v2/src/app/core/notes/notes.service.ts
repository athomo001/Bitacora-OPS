import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import { ApiEnvelope } from '../auth/auth.models';

export interface Notes {
  content: string;
  lastEditedByUsername?: string;
  updatedAt?: string;
}

/** El pizarrón de un departamento (spec/16 §3.7.6, fase 6). Sin departamento, el general. */
export interface Board extends Notes {
  departmentId?: string;
  departmentName?: string;
  /** El admin o el admin de ese departamento. */
  canEdit: boolean;
  /** El admin y el auditor eligen cuál mirar. */
  departments?: { id: string; name: string }[];
}

/** Pizarrón (uno por departamento) y Libreta Personal (Fase 9). */
@Injectable({ providedIn: 'root' })
export class NotesService {
  private readonly http = inject(HttpClient);

  async getAdmin(department?: string): Promise<Board> {
    const params: Record<string, string> = department ? { department } : {};
    return (await firstValueFrom(this.http.get<ApiEnvelope<Board>>('/api/notes/admin', { params }))).data;
  }

  async putAdmin(content: string, departmentId?: string): Promise<Board> {
    return (await firstValueFrom(this.http.put<ApiEnvelope<Board>>('/api/notes/admin', { content, departmentId }))).data;
  }

  async getPersonal(): Promise<Notes> {
    return (await firstValueFrom(this.http.get<ApiEnvelope<Notes>>('/api/notes/personal'))).data;
  }

  async putPersonal(content: string): Promise<Notes> {
    return (await firstValueFrom(this.http.put<ApiEnvelope<Notes>>('/api/notes/personal', { content }))).data;
  }
}
