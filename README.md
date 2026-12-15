# BUSCAR

Buscador de ficheros y carpetas que funciona **directamente en el navegador**, sin instalar nada:

**https://jamanteiga.github.io/BUSCAR/**

Eliges las carpetas o unidades en las que quieres buscar, BUSCAR las recorre una vez y guarda
el índice en el propio navegador. A partir de ahí encuentra cualquier fichero al instante
mientras escribes, con filtros por tipo y por formatos CAD.

![Búsqueda en BUSCAR](site/captura-busqueda.png)

## Funciones

- **Índice** de las carpetas y unidades que elijas (también unidades de red asignadas a una letra o montadas).
  Se guarda en el navegador y se puede reindexar o quitar en **Orígenes**.
- **Búsqueda** instantánea por nombre, con opciones de mayúsculas, palabra completa, ruta completa y
  expresiones regulares; orden por columnas.
- **Filtros**: Todo, Audio, Comprimido, Documento, Ejecutable, Carpeta, Imagen, Vídeo y **CAD**, más un
  botón para cada formato `.IPT .IAM .DRW .DWG .DGN .SLDPRT .SLDASM .SLDDRW .IPJ`.
- **Búsqueda avanzada** (todas/alguna/ninguna palabra, extensiones, carpeta, tamaño, fechas).
- **Menú del botón derecho**: Abrir en el navegador, Descargar, Buscar en esta carpeta, Ver metadatos y
  Copiar nombre / ruta / carpeta.
- **Metadatos de solo lectura**: tipo, tamaño, fechas, formato real detectado, dimensiones de imágenes,
  propiedades de documentos Office y PDF, y huellas SHA-1/SHA-256.
- **Web**: rastrea una dirección hasta la profundidad indicada, lista los ficheros enlazados (filtrables
  igual que los del disco) y busca texto dentro de las páginas.

## Navegadores y limitaciones

- **Chrome, Edge u Opera en un ordenador**: experiencia completa. BUSCAR recuerda las carpetas y, al
  volver, solo pide permiso para leerlas.
- **Brave**: trae desactivado el acceso a carpetas. Para la experiencia completa, abre
  `brave://flags/#file-system-access-api`, cámbialo a **Enabled** y reinicia Brave. Sin activarlo,
  funciona como en Firefox y Safari.
- **Firefox y Safari**: se puede elegir una carpeta e indexarla, y el índice se guarda, pero para abrir
  ficheros hay que volver a elegir la carpeta en cada visita.
- Por seguridad, ningún navegador permite **ejecutar programas** ni abrir el explorador de archivos:
  BUSCAR abre los ficheros en el navegador o los descarga.
- Chrome y Edge no dejan elegir la raíz del disco del sistema (`C:\`) ni la carpeta personal entera;
  hay que elegir las carpetas que contienen los ficheros. Otras unidades (`D:\`, unidades de red) sí.
- **FTP** no está disponible: los navegadores ya no lo admiten.
- La pestaña **Web** solo puede leer sitios que permiten que otras webs lean su contenido (CORS).
- Nada sale del equipo: los ficheros y sus nombres no se envían a ningún servidor.

## Sintaxis de búsqueda

| Ejemplo | Significado |
|---|---|
| `plano pieza` | contiene las dos palabras |
| `dwg\|dgn` | una u otra |
| `!borrador` | no contiene |
| `"texto exacto"` | frase con espacios |
| `*.sldprt`, `pieza??.ipt` | comodines |
| `ext:dwg;dgn`, `cad:` | por extensión / todos los CAD |
| `size:>10mb`, `size:1mb..5mb` | por tamaño |
| `dm:hoy`, `dm:2024-01-31`, `dm:>=2024-01-01` | por fecha de modificación |
| `file:`, `folder:` | solo ficheros / solo carpetas |
| `path:proyectos` | en la ruta completa |
| `regex:^P\d+`, `case:Plano` | expresión regular / mayúsculas |

## Publicación

La carpeta `site/` es la aplicación completa (HTML, CSS y JavaScript sin dependencias). El flujo
`.github/workflows/pages.yml` la publica en GitHub Pages cada vez que cambia en `main`.
En **Settings → Pages → Build and deployment → Source** debe estar seleccionado **GitHub Actions**.

## Desarrollo

```sh
npm test        # pruebas del motor de búsqueda
npm start       # sirve site/ en http://localhost:8080
```
