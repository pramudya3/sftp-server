# SFTP Server with S3 Backend

This is a custom SFTP server implementation in Go that uses AWS S3 as its storage backend. It supports standard SFTP operations like listing files, uploading, downloading, renaming, and deleting files, mapping them directly to S3 objects.

## Features

- **S3 Storage**: All files are stored directly in an AWS S3 bucket.
- **User Isolation**: Users are isolated to their specific prefixes (folders) within the bucket.
- **Configurable**: Uses a `.env` file for AWS credentials, server host, and port.
- **Interactive Listings**: Supports standard directory navigation including `.` and `..` entries.
- **Standard SFTP Support**: Compatible with standard SFTP clients (OpenSSH sftp, FileZilla, etc.).

## Prerequisites

- Go 1.21+
- An AWS Account and an S3 Bucket (or S3-compatible storage like MinIO)
- AWS Credentials with read/write access to the bucket

## Setup

1.  **Clone the repository:**

    ```bash
    git clone https://github.com/pramudya3/sftp-server.git
    cd sftp-server
    ```

2.  **Install dependencies:**

    ```bash
    go mod tidy
    ```

3.  **Configure Environment Variables:**

    Copy the example configuration file:

    ```bash
    cp .env.example .env
    ```

    Edit `.env` and fill in your details:

    ```env
    HOST=0.0.0.0
    PORT=22
    HOST_KEY_PATH=id_rsa

    AWS_ACCESS_KEY_ID=your_access_key
    AWS_SECRET_ACCESS_KEY=your_secret_key
    AWS_DEFAULT_REGION=us-east-1
    AWS_BUCKET=your_bucket_name
    AWS_USE_PATH_STYLE_ENDPOINT=false
    ```

    *Note: Set `AWS_USE_PATH_STYLE_ENDPOINT=true` if you are using localized S3-compatible storage (like MinIO).*

## Usage

1.  **Start the Server:**

    ```bash
    go run cmd/server/main.go
    ```
    Or build and run:
    ```bash
    go build -o sftp-server cmd/server/main.go
    ./sftp-server
    ```

    The server will start listening on the configured `HOST` and `PORT` (default 22).

2.  **Connect with SFTP Client:**

    ```bash
    sftp -P 22 user-1@localhost
    # Password: password
    ```

## Running with Docker

You can also run the server using Docker and Docker Compose.

1.  **Build and Start with Docker Compose:**

    ```bash
    docker-compose up -d --build
    ```

    This will start the server and map port `22` on your host to port `22` in the container.

2.  **Connect to the Docker Instance:**

    ```bash
    sftp -P 22 user-1@localhost
    # Password: password
    ```

## Host Key Generation

The server requires an RSA host key to securely identify itself to clients.

- **Auto-Generation:** If the `HOST_KEY_PATH` file (default `id_rsa`) is missing, the server will automatically generate a new one on startup.
- **Manual Generation:** You can generate one manually using `ssh-keygen`:
    ```bash
    ssh-keygen -t rsa -b 4096 -f id_rsa -N ""
    ```

## CLI Usage Examples (SFTP)

Standard operations work in the SFTP client:

- **List Files (including hidden items):**
    ```sftp
    ls -a
    ```

- **Navigate Directories:**
    ```sftp
    cd test
    cd ..
    ```

- **Manage Files:**
    ```sftp
    put local_file.txt
    get remote_file.txt
    rm old_file.txt
    mkdir new_dir
    rmdir old_dir
    ```

- **Move/Rename:**
    ```sftp
    rename source.txt destination.txt
    ```

## Users

Current demonstration users:

| Username | Password   | S3 Prefix |
| :------- | :--------- | :-------- |
| `user-1` | `password` | `user-1/` |
| `user-2` | `password` | `user-2/` |

## Project Structure

- **`cmd/server/main.go`**: Entry point. Orchestrates package initialization and starts the server.
- **`internal/config/`**: Handles configuration loading from environment variables and `.env`.
- **`internal/auth/`**: Manages user authentication logic and permissions.
- **`internal/handler/`**: Implements the S3-backed filesystem logic for SFTP.
- **`internal/server/`**: Core SSH/SFTP server implementation and session handling.
