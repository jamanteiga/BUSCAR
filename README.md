# BUSCAR

Buscador de ficheros y carpetas que se usa desde el navegador. Un pequeño servicio
instalado en cada equipo indexa las unidades de disco, las carpetas de red y los
servidores FTP que elijas, y ofrece una interfaz web para buscar al instante, filtrar
(también por formatos CAD), abrir o ejecutar lo encontrado y ver sus metadatos.
Además puede rastrear un sitio web desde una URL o IP para listar los ficheros
enlazados y buscar texto dentro de las páginas.

![Búsqueda en BUSCAR](docs/captura-busqueda.png)

## Plataformas

Un único ejecutable sin dependencias para Windows, Linux, macOS, FreeBSD y OpenBSD
(amd64 y arm64). Escrito en Go; la interfaz va incluida dentro del ejecutable.

## Puesta en marcha

```sh
./build.sh                       # genera los ejecutables en dist/
./dist/buscar-linux-amd64 -open  # arranca el servicio y abre el navegador
```

Después abre <http://localhost:7878>, pulsa **Orígenes** y añade las unidades,
carpetas de red (`\\servidor\carpeta` en Windows, la carpeta montada en Linux/macOS)
o servidores FTP que quieras indexar.

Opciones: `-listen 127.0.0.1:7878`, `-data <carpeta>`, `-open`, `-no-scan`, `-version`.

La configuración y el índice se guardan en la carpeta de configuración del usuario
(`%AppData%\buscar`, `~/.config/buscar`, `~/Library/Application Support/buscar`)
o en `BUSCAR_HOME`. El índice se vuelve a generar al arrancar y cada 60 minutos
(`rescanMinutes` en `config.json`).

### Acceso desde otro equipo

Por defecto solo escucha en el propio equipo. Para usarlo desde otro, arranca con
`-listen 0.0.0.0:7878`; el servicio mostrará una URL con `?token=…` que hay que abrir
una vez. Las acciones Abrir y Ejecutar siempre se realizan en el equipo donde corre
el servicio.

## Funciones de la versión 1

- **Índice** de unidades locales, unidades de red y FTP, con exclusión de carpetas y
  estado de cada origen (ficheros, carpetas, errores de acceso).
- **Búsqueda** instantánea por nombre, con opciones de mayúsculas, palabra completa,
  ruta completa y expresiones regulares; orden por columnas.
- **Filtros**: Todo, Audio, Comprimido, Documento, Ejecutable, Carpeta, Imagen, Vídeo
  y **CAD**, más botones para cada formato `.IPT .IAM .DRW .DWG .DGN .SLDPRT .SLDASM
  .SLDDRW .IPJ`.
- **Búsqueda avanzada** (todas/alguna/ninguna palabra, extensiones, carpeta, tamaño, fechas).
- **Menú contextual**: Abrir, Ejecutar, Abrir ubicación, Descargar, Ver metadatos,
  Copiar nombre / ruta / carpeta.
- **Metadatos** de solo lectura: nombre, tipo, tamaño, fechas, permisos, propietario,
  atributos de Windows, dimensiones de imágenes, propiedades de documentos Office y
  huellas MD5/SHA-1/SHA-256 bajo demanda.
- **Web**: rastreo desde una URL o IP hasta la profundidad indicada, lista de ficheros
  enlazados (filtrables igual que los del disco) y búsqueda de texto en las páginas.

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

## Seguridad

- Solo acepta conexiones locales salvo que se configure otra dirección, y entonces exige token.
- Comprueba la cabecera `Host` (protección contra *DNS rebinding*) y una cabecera propia en
  las peticiones que modifican algo (protección CSRF).
- Abrir, ejecutar, descargar y ver metadatos solo se permite dentro de los orígenes indexados.
- Ejecutar pide confirmación.

## Desarrollo

```sh
go test ./...
go run ./cmd/buscar -open
```
