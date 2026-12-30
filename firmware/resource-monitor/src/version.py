def read():
    # Next to settings.ini: both are read from the working directory
    with open('./VERSION') as file:
        return file.read().strip()
