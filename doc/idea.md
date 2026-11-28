# Gestor de archivos dotfiles

Got es un gestor básico de archivos dotfiles los cuales se basan en plantillas para poder crear logicas basicas dependiendo de
variables para configurar diferentes elementos.

## Objetivo

Sincronizar y versionar los archivos de configuración para sistemas Unix, manteniendo la consistencia entre máquinas y teniendo en
cuenta las variaciones entre equipos.


# Tecnologias

- Como lenguaje principal se usa Go, con el motor de plantillas integrado (`text/template`).
- Usar la libreria `ktr0731/go-fuzzyfinder` para la seleccion de los archivos guardados en el repositorio de dotfiles
- Gestionar de forma interna la herramienta Git, para realizar commits, push y pull

# Descripcion de los comandos:

- *init:* Recibe como argumento la url del repositorio git remoto, clonar el repositorio en
