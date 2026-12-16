// Errores de Angular y accesibilidad de las plantillas. El formato lo ve prettier
// y los colores, stylelint.
import angular from 'angular-eslint';

export default [
  ...angular.configs.tsRecommended.map((c) => ({ ...c, files: ['src/**/*.ts'] })),
  { files: ['src/**/*.ts'], processor: angular.processInlineTemplates },
  ...[...angular.configs.templateRecommended, ...angular.configs.templateAccessibility].map((c) => ({ ...c, files: ['src/**/*.html'] })),
  // `!= null` cubre null y undefined a propósito.
  { files: ['src/**/*.html'], rules: { '@angular-eslint/template/eqeqeq': ['error', { allowNullOrUndefined: true }] } },
];
